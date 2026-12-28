//go:build integration

package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func reserve(t *testing.T, q *Queue) *delivery {
	t.Helper()
	d, err := q.claim(t.Context())
	if err != nil || d == nil {
		t.Fatal(d, err)
	}
	return d
}

func makeDue(t *testing.T, q *Queue, id string) {
	t.Helper()
	if err := q.client.ZAdd(t.Context(), q.index, redis.Z{Score: 1, Member: id}).Err(); err != nil {
		t.Fatal(err)
	}
}

func TestWorkerTerminalIndex(t *testing.T) {
	q := testQueue(t, nil)
	ctx := t.Context()
	for _, state := range []string{"canceled", "failed", "succeeded"} {
		submit(t, q, state)
		// 复现终态写入后清理索引失败，同时覆盖早期版本未设置过期时间的记录。
		if err := q.client.HSet(ctx, q.index+":"+state, "state", state).Err(); err != nil {
			t.Fatal(err)
		}
		if d, err := q.claim(ctx); err != nil || d != nil {
			t.Fatal("领取了终态任务", d, err)
		}
		s, err := q.Status(ctx, state)
		if err != nil || s.State != state || s.Attempt != 0 {
			t.Fatal(s, err)
		}
		if q.client.ZCard(ctx, q.index).Val() != 0 || q.client.TTL(ctx, q.index+":"+state).Val() <= 0 {
			t.Fatal("残留索引或未恢复终态保留时间")
		}
	}
}

func TestWorkerEnqueueRepair(t *testing.T) {
	q := testQueue(t, func(c *Config) { c.RetryDelay = time.Minute })
	ctx := t.Context()
	// 仅在本测试命名空间制造索引写入错误，不需要修改 Redis 用户权限。
	if err := q.client.Set(ctx, q.index, "wrong-type", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Enqueue(ctx, job("repair")); err == nil {
		t.Fatal("索引写入失败却报告投递成功")
	}
	if _, err := q.Status(ctx, "repair"); !errors.Is(err, ErrNotFound) {
		t.Fatal("不应留下孤立的任务记录", err)
	}
	if err := q.client.Del(ctx, q.index).Err(); err != nil {
		t.Fatal(err)
	}
	submit(t, q, "repair")
	restore := func() {
		t.Helper()
		if err := q.client.ZRem(ctx, q.index, "repair").Err(); err != nil {
			t.Fatal(err)
		}
		if created, err := q.Enqueue(ctx, job("repair")); created || err != nil {
			t.Fatal(created, err)
		}
	}
	restore()
	d := reserve(t, q)
	startDelivery(t, q, d)
	if state, err := q.finish(ctx, d, "handler_error"); err != nil || state != "retrying" {
		t.Fatal(state, err)
	}
	due, err := q.client.ZScore(ctx, q.index, d.ID).Result()
	if err != nil {
		t.Fatal(err)
	}
	restore()
	if score, err := q.client.ZScore(ctx, q.index, d.ID).Result(); err != nil || score != due {
		t.Fatal("重投改变了重试时刻", score, due, err)
	}
}

// 仅在指定脚本操作的第一次有效调用上模拟请求失败或丢失响应。
type scriptFault struct {
	op     string
	before bool
	hit    atomic.Bool
}

func (*scriptFault) DialHook(next redis.DialHook) redis.DialHook { return next }
func (*scriptFault) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (h *scriptFault) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		if (cmd.Name() != "evalsha" && cmd.Name() != "eval") || len(cmd.Args()) < 5 || cmd.Args()[4] != h.op {
			return next(ctx, cmd)
		}
		if h.before && !h.hit.Swap(true) {
			return io.ErrClosedPipe
		}
		err := next(ctx, cmd)
		if !h.before && err == nil && !h.hit.Swap(true) {
			return io.ErrUnexpectedEOF
		}
		return err
	}
}

func TestWorkerLostReply(t *testing.T) {
	for _, op := range []string{"claim", "start"} {
		t.Run(op, func(t *testing.T) {
			q := testQueue(t, func(c *Config) { c.Concurrency = 1; c.MaxAttempts = 1 })
			ctx := t.Context()
			submit(t, q, op)
			hook := &scriptFault{op: op}
			q.client.AddHook(hook)
			if op == "claim" {
				if d, err := q.claim(ctx); !errors.Is(err, io.ErrUnexpectedEOF) || d != nil {
					t.Fatal(d, err)
				}
				if s := waitState(t, q, op, "reserved"); s.Attempt != 0 {
					t.Fatal("预留消耗了执行次数", s)
				}
				makeDue(t, q, op)
			}
			var calls atomic.Int32
			stop, done := consume(t, q, func(_ context.Context, task Task) error {
				if task.Attempt != 1 {
					t.Error(task)
				}
				calls.Add(1)
				return nil
			})
			s := waitState(t, q, op, "succeeded")
			stop()
			if err := <-done; err != nil || !hook.hit.Load() || calls.Load() != 1 || s.Attempt != 1 {
				t.Fatal(err, hook.hit.Load(), calls.Load(), s)
			}
		})
	}
}

type beforeStart func()

func (f beforeStart) Write(p []byte) (int, error) {
	f()
	return len(p), nil
}

func TestWorkerStaleBeforeStart(t *testing.T) {
	q := testQueue(t, nil)
	ctx := t.Context()
	for _, id := range []string{"takeover", "cancel"} {
		submit(t, q, id)
		old := reserve(t, q)
		// 在预留后的同步日志输出期间让其他消费者接管并完成，或直接取消。
		log := slog.New(slog.NewTextHandler(beforeStart(func() {
			if id == "cancel" {
				if s, err := q.Cancel(ctx, id); err != nil || s != "canceled" {
					t.Fatal(s, err)
				}
				return
			}
			makeDue(t, q, id)
			current := reserve(t, q)
			startDelivery(t, q, current)
			if s, err := q.finish(ctx, current, ""); err != nil || s != "succeeded" {
				t.Fatal(s, err)
			}
		}), nil))
		called := false
		err := q.execute(ctx, old, func(context.Context, Task) error { called = true; return nil }, log)
		if called || !errors.Is(err, ErrLeaseLost) {
			t.Fatal("过期凭据启动了处理器", id, called, err)
		}
	}
}

func TestWorkerDrainCommitFailure(t *testing.T) {
	q := testQueue(t, func(c *Config) { c.Concurrency = 1 })
	hook := &scriptFault{op: "finish", before: true}
	q.client.AddHook(hook)
	submit(t, q, "drain")
	entered, release := make(chan struct{}), make(chan struct{})
	stop, done := consume(t, q, func(ctx context.Context, _ Task) error {
		close(entered)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	select {
	case <-entered:
	case <-time.After(4 * time.Second):
		t.Fatal("任务未进入处理器")
	}
	stop()
	close(release)
	if err := <-done; !errors.Is(err, io.ErrClosedPipe) || !strings.Contains(err.Error(), "drain") {
		t.Fatal("排空未返回提交错误及任务标识", err)
	}
	waitState(t, q, "drain", "running")
	makeDue(t, q, "drain")
	next := reserve(t, q)
	startDelivery(t, q, next)
	if next.Attempt != 2 {
		t.Fatal("未能接管未提交的任务", next)
	}
}
