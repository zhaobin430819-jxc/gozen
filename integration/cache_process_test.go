//go:build integration

package integration

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"gozen.com/framework/internal/bootstrap"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/cache"
)

func cacheProcessConfig(id string) config.Config {
	return config.Config{
		Redis: config.Redis{Enabled: true, Addr: os.Getenv("GOZEN_TEST_REDIS_ADDR"), Timeout: time.Second, PoolSize: 4},
		Cache: config.Cache{Driver: "multi", Instance: "default", Namespace: id, InvalidationChannel: id, MaxEntries: 8, TTL: time.Minute},
	}
}

// 子进程持有独立的本地缓存和订阅连接，使用标准输入输出同步每次操作。
func runCachePeer(t *testing.T, id string) {
	ctx := t.Context()
	r, err := bootstrap.Open(ctx, "peer", cacheProcessConfig(id), slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	}()
	input := bufio.NewScanner(os.Stdin)
	for input.Scan() {
		cmd := input.Text()
		reply := "ok"
		switch cmd {
		case "delete":
			err = r.Cache.Delete(ctx, "key")
		case "get":
			var v []byte
			v, err = r.Cache.Get(ctx, "key")
			reply = string(v)
		default:
			ttl := time.Minute
			if cmd == "short" {
				ttl = 2 * time.Second
			}
			err = r.Cache.Set(ctx, "key", []byte(cmd), ttl)
		}
		if err != nil {
			t.Fatal(err)
		}
		fmt.Println(reply)
	}
	if err := input.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestCacheProcesses(t *testing.T) {
	if id := os.Getenv("GOZEN_CACHE_PEER"); id != "" {
		runCachePeer(t, id)
		return
	}
	if os.Getenv("GOZEN_TEST_REDIS_ADDR") == "" {
		t.Skip("仅在隔离联调中模拟断线和发布失败")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	id := uuid.NewString()
	key := id + ":key"
	cfg := cacheProcessConfig(id)
	admin := redis.NewClient(&redis.Options{Addr: cfg.Redis.Addr})
	defer admin.Close()
	run := func(args ...any) {
		t.Helper()
		if err := admin.Do(ctx, args...).Err(); err != nil {
			t.Fatal(err)
		}
	}
	// 只断开本次测试的订阅者，不影响另一个进程及其他频道。
	cfg.Redis.Username, cfg.Redis.Password = id, uuid.NewString()
	run("ACL", "SETUSER", id, "on", ">"+cfg.Redis.Password, "~"+id+":*", "&"+id,
		"+get", "+set", "+del", "+pttl", "+multi", "+exec", "+subscribe", "+publish", "+ping")
	defer admin.Do(ctx, "ACL", "DELUSER", id)
	r, err := bootstrap.Open(ctx, "reader", cfg, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	multi := r.Cache.Store.(*cache.Multi)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCacheProcesses$")
	cmd.Env = []string{"GOZEN_CACHE_PEER=" + id, "GOZEN_TEST_REDIS_ADDR=" + cfg.Redis.Addr}
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cancel()
			_ = cmd.Wait()
		}
	}()
	replies := bufio.NewScanner(out)
	peer := func(op, want string) {
		t.Helper()
		if _, err := fmt.Fprintln(in, op); err != nil {
			t.Fatal(err)
		}
		if !replies.Scan() || replies.Text() != want {
			t.Fatalf("子进程 %s 返回 %q，期望 %q，%v", op, replies.Text(), want, replies.Err())
		}
	}
	wait := func(label string, ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for !ready() {
			if ctx.Err() != nil || time.Now().After(deadline) {
				t.Fatalf("%s超时", label)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	subscribers := func(n int64) {
		t.Helper()
		wait("订阅数变化", func() bool {
			counts, err := admin.PubSubNumSub(ctx, id).Result()
			return err == nil && counts[id] == n
		})
	}
	read := func(want string) {
		t.Helper()
		wait("读取 "+want, func() bool {
			v, err := r.Cache.Get(ctx, "key")
			if want == "" {
				return errors.Is(err, cache.ErrMiss)
			}
			return err == nil && string(v) == want
		})
	}
	run("SET", key, "first", "EX", 60)
	subscribers(2)
	read("first")
	// 只改远端并发往其他频道，本地副本应保留到正确频道收到失效消息。
	run("SET", key, "other", "EX", 60)
	if n, err := admin.Publish(ctx, id+".other", "other:"+key).Result(); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	read("first")
	peer("updated", "ok")
	read("updated")
	peer("delete", "ok")
	read("")

	// 另一个写入者未发通知时，Redis 条件写入仍需保护已有数据。
	v, err := r.Cache.GetOrLoad(ctx, "parallel", func(ctx context.Context) ([]byte, error) {
		return []byte("old"), admin.Set(ctx, id+":parallel", "new", time.Minute).Err()
	})
	if err != nil || string(v) != "new" {
		t.Fatal("回源覆盖了并发写入", string(v), err)
	}
	if v, err := admin.Get(ctx, id+":parallel").Result(); err != nil || v != "new" {
		t.Fatal("Redis 中的并发写入丢失", v, err)
	}
	// 让业务回源跨越整段断线窗口，并确认它不能写回重连之前的结果。
	loading, resume := make(chan struct{}), make(chan struct{})
	loaded := make(chan error, 1)
	go func() {
		v, err := r.Cache.GetOrLoad(ctx, "loader", func(ctx context.Context) ([]byte, error) {
			close(loading)
			select {
			case <-resume:
				return []byte("old"), nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		})
		if err == nil && string(v) != "new" {
			err = fmt.Errorf("重连后的回源结果为 %q", v)
		}
		loaded <- err
	}()
	select {
	case <-loading:
	case err := <-loaded:
		t.Fatal("回源提前结束", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	run("SET", key, "before", "EX", 60)
	read("before")
	if multi.Reconnects() != 0 {
		t.Fatal("首次订阅被计为重连")
	}
	run("ACL", "SETUSER", id, "off")
	run("CLIENT", "KILL", "USER", id)
	subscribers(1)
	peer("during", "ok")
	run("SET", id+":loader", "new", "EX", 60)
	read("before")
	run("ACL", "SETUSER", id, "on")
	subscribers(2)
	wait("重新订阅", func() bool { return multi.Reconnects() > 0 })
	close(resume)
	if err := <-loaded; err != nil {
		t.Fatal(err)
	}
	if v, err := admin.Get(ctx, id+":loader").Result(); err != nil || v != "new" {
		t.Fatal("重连后旧值写回 Redis", v, err)
	}
	read("during")
	peer("short", "ok")
	read("short")

	// 禁止发布但保留数据写权限，模拟写成功、通知失败的非原子窗口。
	run("ACL", "SETUSER", id, "-publish")
	if err := r.Cache.Set(ctx, "key", []byte("fresh"), time.Minute); err == nil || multi.PublishErrors() != 1 {
		t.Fatal("未记录发布错误", err)
	}
	if v, err := admin.Get(ctx, key).Result(); err != nil || v != "fresh" {
		t.Fatal("远端写入未生效", v, err)
	}
	peer("get", "short")
	time.Sleep(2100 * time.Millisecond)
	peer("get", "fresh")
	if err := r.Cache.Delete(ctx, "key"); err == nil || multi.PublishErrors() != 2 {
		t.Fatal("未记录删除通知错误", err)
	}
	if n, err := admin.Exists(ctx, key).Result(); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	subscribers(1)
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	subscribers(0)
}
