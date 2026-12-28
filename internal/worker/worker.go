package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

type Handler func(context.Context, Task) error

// Serve 由固定数量的消费循环直接执行任务。取消监听只停止领取，先给在途任务排空时间。
func (q *Queue) Serve(ctx context.Context, handlers map[string]Handler, log *slog.Logger) error {
	if len(handlers) == 0 {
		return fmt.Errorf("未注册任务处理器")
	}
	running, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	var wg sync.WaitGroup
	// 停止领取后每个循环最多再报告一次错误，避免在长期运行中累积历史故障。
	drainErrors := make([]error, q.cfg.Concurrency)
	for slot := range q.cfg.Concurrency {
		wg.Go(func() {
			for ctx.Err() == nil {
				// 已发出的领取请求需要得到结果，避免退出时丢弃刚取得的租约。
				d, err := q.claim(running)
				if d != nil {
					err = q.execute(running, d, handlers[d.Kind], log)
				} else if err != nil {
					err = fmt.Errorf("领取任务失败: %w", err)
				}
				if err != nil {
					if ctx.Err() != nil {
						drainErrors[slot] = err
						return
					}
					log.Error("任务队列异常", "error", err)
				}
				if d != nil && err == nil {
					continue
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(q.cfg.PollInterval):
				}
			}
		})
	}
	<-ctx.Done()
	log.Info("停止领取，等待在途任务完成")
	done := make(chan error, 1)
	go func() {
		wg.Wait()
		done <- errors.Join(drainErrors...)
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(q.cfg.DrainTimeout):
		cancel()
	}
	// 处理器应响应上下文。超时后进程返回错误，其他消费者可在租约到期后接管。
	select {
	case err := <-done:
		return errors.Join(fmt.Errorf("排空超时，已取消在途任务"), err)
	case <-time.After(3 * time.Second):
		return fmt.Errorf("排空超时，仍有处理器未响应取消")
	}
}

func invoke(ctx context.Context, handler Handler, task Task) (reason string) {
	defer func() {
		if recover() != nil {
			reason = "panic"
		}
	}()
	if handler == nil {
		return "unknown_handler"
	}
	var err error
	if ctx.Err() == nil {
		err = handler(ctx, task)
	}
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "timeout"
	case ctx.Err() != nil:
		return "interrupted"
	case err != nil:
		return "handler_error"
	default:
		return ""
	}
}

func (q *Queue) execute(parent context.Context, d *delivery, handler Handler, log *slog.Logger) error {
	log = log.With("id", d.ID, "kind", d.Kind)
	log.Info("已预留任务")
	// 日志输出也可能阻塞，最后一次租约检查要放在这些操作之后。
	if err := q.start(parent, d); err != nil {
		return fmt.Errorf("确认任务 %s 的执行租约失败: %w", d.ID, err)
	}
	ctx, cancel := context.WithTimeout(parent, q.cfg.TaskTimeout)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(min(q.cfg.Lease/3, 500*time.Millisecond))
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				state, err := q.renew(ctx, d)
				if ctx.Err() != nil {
					return
				}
				if err != nil || state != "running" {
					cancel()
					if state != "canceling" {
						log.Warn("任务续租失败", "attempt", d.Attempt, "state", state, "error", err)
					}
					return
				}
			}
		}
	}()
	reason := invoke(ctx, handler, d.Task)
	cancel()
	<-done
	// 即使任务超时或被取消，仍需有独立的时间预算提交最终状态。
	commit, release := context.WithTimeout(context.WithoutCancel(parent), 2*time.Second)
	defer release()
	state, err := q.finish(commit, d, reason)
	if err != nil {
		return fmt.Errorf("提交任务 %s 第 %d 次执行状态失败: %w", d.ID, d.Attempt, err)
	}
	if state == "failed" || state == "retrying" {
		log.Warn("任务执行失败", "attempt", d.Attempt, "state", state, "reason", reason)
	} else {
		log.Info("任务处理结束", "attempt", d.Attempt, "state", state)
	}
	return nil
}
