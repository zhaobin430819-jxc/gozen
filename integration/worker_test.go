//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"gozen.com/framework/internal/worker"
)

// 只启动独立命令，两个调度器应按 UTC 时刻去重，消费者可在投递完成后启动。
func TestWorkerProcesses(t *testing.T) {
	addr := os.Getenv("GOZEN_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("需要隔离的 Redis")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "worker")
	build := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-o", exe, "./cmd/worker")
	build.Dir = ".."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("编译 Worker: %v %s", err, out)
	}
	ns := uuid.NewString()
	config := fmt.Sprintf(`namespace: %s
pollInterval: 30ms
retryDelay: 50ms
schedules:
  - name: tick
    spec: "@every 1s"
    kind: hello
`, ns)
	file := filepath.Join(dir, "tasks.yaml")
	if err := os.WriteFile(file, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(&redis.Options{Addr: addr})
	index := "gozen:jobs:{" + ns + "}:due"
	t.Cleanup(func() {
		defer client.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		keys, err := client.Keys(ctx, index+"*").Result()
		if err != nil {
			t.Error(err)
		} else if len(keys) > 0 {
			if err := client.Del(ctx, keys...).Err(); err != nil {
				t.Error(err)
			}
		}
	})
	command := func(args ...string) *exec.Cmd {
		cmd := exec.Command(exe, args...)
		cmd.Dir = dir
		cmd.Env = []string{"WORKER_REDIS_ADDR=" + addr, "WORKER_CONFIG=" + file}
		return cmd
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := command(args...).CombinedOutput()
		if err != nil {
			t.Fatalf("worker %v: %v %s", args, err, out)
		}
		return string(out)
	}
	type process struct {
		cmd *exec.Cmd
		log *os.File
	}
	start := func(name string) *process {
		t.Helper()
		log, err := os.CreateTemp(dir, "*.log")
		if err != nil {
			t.Fatal(err)
		}
		p := &process{command(name), log}
		p.cmd.Stdout, p.cmd.Stderr = log, log
		if err := p.cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if p.cmd.ProcessState == nil {
				_ = p.cmd.Process.Kill()
				_ = p.cmd.Wait()
			}
			log.Close()
			if t.Failed() {
				data, _ := os.ReadFile(log.Name())
				t.Log(string(data))
			}
		})
		return p
	}
	stop := func(p *process) {
		t.Helper()
		if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- p.cmd.Wait() }()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			_ = p.cmd.Process.Kill()
			<-done
			t.Fatal("任务进程未按时停止")
		}
	}
	wait := func(check func() bool) {
		t.Helper()
		until := time.Now().Add(10 * time.Second)
		for !check() {
			if time.Now().After(until) {
				t.Fatal("等待队列状态超时")
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	run("config", "validate")
	if !strings.Contains(run("enqueue", "hello", "--id", "manual"), `"created":true`) || !strings.Contains(run("enqueue", "hello", "--id", "manual"), `"created":false`) {
		t.Fatal("重复投递结果不符")
	}
	run("enqueue", "hello", "--id", "drop")
	if !strings.Contains(run("cancel", "drop"), `"state":"canceled"`) {
		t.Fatal("未能取消积压任务")
	}
	a, b := start("cron"), start("cron")
	wait(func() bool {
		for _, p := range []*process{a, b} {
			data, _ := os.ReadFile(p.log.Name())
			if strings.Contains(string(data), `"created":false`) {
				return true
			}
		}
		return false
	})
	stop(a)
	stop(b)
	ids, err := client.ZRange(t.Context(), index, 0, -1).Result()
	if err != nil || len(ids) < 2 {
		t.Fatal(ids, err)
	}
	consumer := start("serve")
	for _, id := range ids {
		if id != "manual" && !strings.HasPrefix(id, "cron:tick:") {
			t.Fatal(id)
		}
		wait(func() bool { return client.HGet(t.Context(), index+":"+id, "state").Val() == "succeeded" })
		var state worker.Status
		if err := json.Unmarshal([]byte(run("status", id)), &state); err != nil || state.ID != id || state.State != "succeeded" || state.Attempt != 1 {
			t.Fatal(state, err)
		}
	}
	stop(consumer)
}
