package bootstrap

import (
	"context"
	"log/slog"
	"time"
)

// Status 返回最近一次检查结果，不触发网络请求。
func (l *lifecycle) Status(name string) (string, bool) {
	e, ok := l.entries[name]
	if !ok {
		return "", false
	}
	return e.state.Load().(string), true
}
func (r *lifecycle) Check(ctx context.Context) error {
	if !r.begin() {
		return context.Canceled
	}
	defer r.workers.Done()
	for _, check := range r.checks {
		if err := check(ctx); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (e *entry) watch(log *slog.Logger) func(context.Context) error {
	return func(ctx context.Context) error {
		var err error
		if !e.started.Load() {
			err = e.item.Start(ctx)
			e.started.Store(err == nil)
		}
		if err == nil && ctx.Err() == nil {
			err = e.item.Health(ctx)
		}
		if ctx.Err() == context.DeadlineExceeded {
			err = ctx.Err()
		}
		if ctx.Err() == context.Canceled {
			return ctx.Err()
		}
		next := "healthy"
		if err != nil {
			next = "unavailable"
		}
		old := e.state.Swap(next)
		if old != next {
			if err != nil {
				log.WarnContext(ctx, "dependency unavailable", "dependency", e.item.Name())
			} else if old == "unavailable" {
				log.InfoContext(ctx, "dependency recovered", "dependency", e.item.Name())
			}
		}
		return err
	}
}

func (l *lifecycle) monitor(check func(context.Context) error, delay bool) {
	ctx, cancel := context.WithCancel(context.Background())
	l.stops = append(l.stops, cancel)
	l.workers.Go(func() {
		ticker := time.NewTicker(l.health.Interval)
		defer ticker.Stop()
		for ctx.Err() == nil {
			if delay {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
			delay = true
			probe, finish := context.WithTimeout(ctx, l.health.Timeout)
			_ = check(probe)
			finish()
		}
	})
}
