//go:build integration

package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

func testQueue(t *testing.T, customize func(*Config)) *Queue {
	t.Helper()
	addr := os.Getenv("GOZEN_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("需要隔离的 Redis")
	}
	cfg := Config{Namespace: uuid.NewString(), Concurrency: 2, MaxAttempts: 3, PollInterval: 15 * time.Millisecond, TaskTimeout: 10 * time.Second, Lease: 3 * time.Second, RetryDelay: 80 * time.Millisecond, Retention: time.Hour, DrainTimeout: time.Second}
	cfg.Redis.Addr = addr
	if customize != nil {
		customize(&cfg)
	}
	q, err := Open(t.Context(), cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer q.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		keys, err := q.client.Keys(ctx, q.index+"*").Result()
		if err != nil {
			t.Error(err)
		} else if len(keys) > 0 {
			if err := q.client.Del(ctx, keys...).Err(); err != nil {
				t.Error(err)
			}
		}
	})
	return q
}

func job(id string) Task { return Task{ID: id, Kind: "demo", Payload: []byte("{}")} }

func submit(t *testing.T, q *Queue, id string) {
	t.Helper()
	if ok, err := q.Enqueue(t.Context(), job(id)); !ok || err != nil {
		t.Fatal(id, err)
	}
}

func startDelivery(t *testing.T, q *Queue, d *delivery) {
	t.Helper()
	if err := q.start(t.Context(), d); err != nil {
		t.Fatal(err)
	}
}

func waitState(t *testing.T, q *Queue, id, state string) Status {
	t.Helper()
	end := time.Now().Add(8 * time.Second)
	for {
		s, err := q.Status(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if s.State == state {
			return s
		}
		if time.Now().After(end) {
			t.Fatalf("等待 %s，实际 %+v", state, s)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func consume(t *testing.T, q *Queue, handler Handler) (context.CancelFunc, <-chan error) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- q.Serve(ctx, map[string]Handler{"demo": handler}, slog.New(slog.NewTextHandler(io.Discard, nil)))
		close(done)
	}()
	t.Cleanup(func() {
		stop()
		select {
		case <-done:
		case <-time.After(6 * time.Second):
			t.Error("消费者未停止")
		}
	})
	return stop, done
}

func TestWorkerDelivery(t *testing.T) {
	q := testQueue(t, nil)
	ctx := t.Context()
	var created atomic.Int32
	var wg sync.WaitGroup
	for range 24 {
		wg.Go(func() {
			ok, err := q.Enqueue(ctx, job("same"))
			if err != nil {
				t.Error(err)
			}
			if ok {
				created.Add(1)
			}
		})
	}
	wg.Wait()
	if created.Load() != 1 {
		t.Fatal(created.Load())
	}
	other := job("same")
	other.Payload = []byte("42")
	if _, err := q.Enqueue(ctx, other); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	// 两个独立的连接池并发领取，同一任务只能由一方取得。
	peer, err := Open(ctx, q.cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	results := make(chan *delivery, 2)
	for _, consumer := range []*Queue{q, peer} {
		wg.Go(func() {
			d, err := consumer.claim(ctx)
			if err != nil {
				t.Error(err)
			}
			if d != nil {
				results <- d
			}
		})
	}
	wg.Wait()
	if len(results) != 1 {
		t.Fatal(len(results))
	}
	first := <-results
	startDelivery(t, q, first)
	// 用 Redis 索引模拟进程崩溃后的过期租约。
	if err := q.client.ZAdd(ctx, q.index, redis.Z{Score: 1, Member: first.ID}).Err(); err != nil {
		t.Fatal(err)
	}
	second, err := q.claim(ctx)
	if err != nil || second == nil {
		t.Fatal(second, err)
	}
	startDelivery(t, q, second)
	if second.Attempt != 2 {
		t.Fatal(second)
	}
	if state, err := peer.renew(ctx, first); err != nil || state != "lost" {
		t.Fatal(state, err)
	}
	if _, err := peer.finish(ctx, first, ""); !errors.Is(err, ErrLeaseLost) {
		t.Fatal(err)
	}
	if state, err := q.finish(ctx, second, ""); err != nil || state != "succeeded" {
		t.Fatal(state, err)
	}
	if ok, err := q.Enqueue(ctx, job("same")); ok || err != nil {
		t.Fatal(ok, err)
	}
	if ttl := q.client.TTL(ctx, q.index+":same").Val(); ttl <= 0 {
		t.Fatal(ttl)
	}
	if s, err := q.Cancel(ctx, "same"); err != nil || s != "succeeded" {
		t.Fatal(s, err)
	}
	if _, err := q.Cancel(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestWorkerCancelAndRetry(t *testing.T) {
	q := testQueue(t, nil)
	ctx := t.Context()
	submit(t, q, "queued")
	if state, err := q.Cancel(ctx, "queued"); err != nil || state != "canceled" {
		t.Fatal(state, err)
	}
	canceled := make(chan struct{})
	consume(t, q, func(ctx context.Context, task Task) error {
		switch task.ID {
		case "running":
			<-ctx.Done()
			close(canceled)
			return nil
		case "retry":
			if task.Attempt == 1 {
				panic("重试")
			}
			if task.Attempt == 3 {
				return nil
			}
		case "queued":
			t.Error("已取消的任务仍被执行")
		}
		return errors.New("临时失败")
	})
	for _, id := range []string{"running", "retry", "fail"} {
		submit(t, q, id)
	}
	waitState(t, q, "running", "running")
	if state, err := q.Cancel(ctx, "running"); err != nil || state != "canceling" {
		t.Fatal(state, err)
	}
	waitState(t, q, "running", "canceled")
	select {
	case <-canceled:
	default:
		t.Fatal("处理器未收到取消")
	}
	if s := waitState(t, q, "retry", "succeeded"); s.Attempt != 3 {
		t.Fatal(s)
	}
	if s := waitState(t, q, "fail", "failed"); s.Attempt != 3 || s.Reason != "handler_error" {
		t.Fatal(s)
	}
	if s := waitState(t, q, "queued", "canceled"); s.Attempt != 0 {
		t.Fatal(s)
	}
}

func TestWorkerDrain(t *testing.T) {
	q := testQueue(t, nil)
	gate := make(chan struct{})
	entered := make(chan string, 4)
	stop, done := consume(t, q, func(ctx context.Context, task Task) error {
		entered <- task.ID
		select {
		case <-gate:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	for _, id := range []string{"a", "b", "c", "d"} {
		submit(t, q, id)
	}
	var active []string
	for range 2 {
		select {
		case id := <-entered:
			active = append(active, id)
		case <-time.After(3 * time.Second):
			t.Fatal("没有达到并发上限")
		}
	}
	select {
	case <-entered:
		t.Fatal("超过并发上限")
	case <-time.After(100 * time.Millisecond):
	}
	stop()
	select {
	case <-done:
		t.Fatal("未等待在途任务")
	case <-time.After(50 * time.Millisecond):
	}
	close(gate)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("排空超时")
	}
	for _, id := range active {
		waitState(t, q, id, "succeeded")
	}
	if len(entered) != 0 || q.client.ZCard(t.Context(), q.index).Val() != 2 {
		t.Fatal("停机后仍在领取任务")
	}
}

func TestWorkerTimeout(t *testing.T) {
	for _, drain := range []bool{false, true} {
		q := testQueue(t, func(c *Config) {
			c.MaxAttempts = 1
			if drain {
				c.DrainTimeout = 100 * time.Millisecond
			} else {
				c.TaskTimeout = 100 * time.Millisecond
			}
		})
		stop, done := consume(t, q, func(ctx context.Context, task Task) error { <-ctx.Done(); return nil })
		submit(t, q, "slow")
		reason := "timeout"
		if drain {
			waitState(t, q, "slow", "running")
			stop()
			if err := <-done; err == nil {
				t.Fatal("未报告排空超时")
			}
			reason = "interrupted"
		}
		if s := waitState(t, q, "slow", "failed"); s.Reason != reason {
			t.Fatal(s)
		}
		stop()
	}
}

func TestWorkerRenewAndRecover(t *testing.T) {
	q := testQueue(t, func(c *Config) { c.Concurrency = 1; c.MaxAttempts = 1 })
	ctx := t.Context()
	submit(t, q, "abandoned")
	d, err := q.claim(ctx)
	if err != nil || d == nil {
		t.Fatal(d, err)
	}
	startDelivery(t, q, d)
	if err := q.client.ZAdd(ctx, q.index, redis.Z{Member: d.ID, Score: 1}).Err(); err != nil {
		t.Fatal(err)
	}
	if next, err := q.claim(ctx); err != nil || next != nil {
		t.Fatal(next, err)
	}
	if s := waitState(t, q, d.ID, "failed"); s.Reason != "lease_expired" || s.Attempt != 1 {
		t.Fatal(s)
	}

	ready, release := make(chan struct{}), make(chan struct{})
	consume(t, q, func(ctx context.Context, task Task) error {
		close(ready)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return nil
		}
	})
	submit(t, q, "long")
	select {
	case <-ready:
	case <-time.After(4 * time.Second):
		t.Fatal("任务未开始")
	}
	// 跨过初始租期，再从队列尝试领取，活跃任务必须仍由原消费者持有。
	time.Sleep(q.cfg.Lease + 100*time.Millisecond)
	if next, err := q.claim(ctx); err != nil || next != nil {
		t.Fatal(next, err)
	}
	if s, err := q.Status(ctx, "long"); err != nil || s.State != "running" {
		t.Fatal(s, err)
	}
	close(release)
	waitState(t, q, "long", "succeeded")
}

func TestWorkerCancelBoundary(t *testing.T) {
	q := testQueue(t, func(c *Config) { c.RetryDelay = time.Minute })
	ctx := t.Context()
	for _, id := range []string{"delayed", "canceling", "orphan"} {
		submit(t, q, id)
		d, err := q.claim(ctx)
		if d == nil || err != nil {
			t.Fatal(d, err)
		}
		startDelivery(t, q, d)
		switch id {
		case "delayed":
			if s, err := q.finish(ctx, d, "handler_error"); err != nil || s != "retrying" {
				t.Fatal(s, err)
			}
			if s, err := q.Cancel(ctx, id); err != nil || s != "canceled" {
				t.Fatal(s, err)
			}
		case "canceling":
			if _, err := q.Cancel(ctx, id); err != nil {
				t.Fatal(err)
			}
			if s, err := q.finish(ctx, d, ""); err != nil || s != "canceled" {
				t.Fatal(s, err)
			}
		case "orphan":
			if _, err := q.Cancel(ctx, id); err != nil {
				t.Fatal(err)
			}
			if err := q.client.ZAdd(ctx, q.index, redis.Z{Score: 1, Member: id}).Err(); err != nil {
				t.Fatal(err)
			}
			if next, err := q.claim(ctx); err != nil || next != nil {
				t.Fatal(next, err)
			}
		}
		waitState(t, q, id, "canceled")
	}
	if n, err := q.client.ZCard(ctx, q.index).Result(); n != 0 || err != nil {
		t.Fatal(n, err)
	}
}
