package bootstrap

import (
	"context"
	"errors"
	"fmt"
	builtins "gozen.com/framework/internal/bootstrap/providers"
	"gozen.com/framework/internal/config"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

type entry struct {
	item    Component
	started atomic.Bool
	state   atomic.Value
}

type lifecycle struct {
	entries  map[string]*entry
	started  []*entry
	checks   []func(context.Context) error
	health   config.Health
	stops    []context.CancelFunc
	workers  sync.WaitGroup
	once     sync.Once
	gate     sync.Mutex
	closed   bool
	monitors []func()
}

// Open 在注册路由前按配置启动组件，任何一步失败都回收已创建的资源。
func Open(ctx context.Context, name string, c config.Config, log *slog.Logger, extensions ...Factory) (*Resources, error) {
	return OpenWithProviders(ctx, name, c, log, nil, extensions...)
}

// OpenWithProviders 先校验依赖图，随后启动声明式组件，最后按原顺序启动旧工厂。
func OpenWithProviders(ctx context.Context, name string, c config.Config, log *slog.Logger, providers []Provider, extensions ...Factory) (*Resources, error) {
	if c.Server.StartupTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Server.StartupTimeout)
		defer cancel()
	}
	h := c.Health
	if h.Interval <= 0 {
		h.Interval = 5 * time.Second
	}
	if h.Timeout <= 0 {
		h.Timeout = 2 * time.Second
	}
	if h.CloseTimeout <= 0 {
		h.CloseTimeout = 2 * time.Second
	}
	r := &Resources{lifecycle: &lifecycle{entries: map[string]*entry{}, health: h}}
	var builtin []Provider
	for _, u := range builtins.Plan(&r.Resources, name, c, log) {
		builtin = append(builtin, Provider{
			Name: u.ID, DependsOn: u.Dependencies, Required: u.Required,
			// 可选连接池仅在本地构造失败时返回启动错误，禁止重试错误配置。
			RejectStartError: func(error) bool { return true },
			Factory:          func(*Resources) Component { return u },
		})
	}
	plan, err := ordered(append(builtin, providers...))
	if err != nil {
		return nil, err
	}
	for _, factory := range extensions {
		plan = append(plan, Provider{Factory: factory})
	}
	for _, p := range plan {
		if err := r.start(ctx, log, p); err != nil {
			return nil, errors.Join(err, r.Close())
		}
	}
	for _, monitor := range r.monitors {
		monitor()
	}
	r.monitors = nil
	return r, nil
}

func (r *Resources) start(ctx context.Context, log *slog.Logger, p Provider) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if p.Factory == nil {
		return errors.New("nil component factory")
	}
	item := p.Factory(r)
	if item == nil || item.Name() == "" || (p.Name != "" && item.Name() != p.Name) || r.entries[item.Name()] != nil {
		return errors.New("invalid or duplicate component")
	}
	name := item.Name()

	optional := p.Required != nil && !*p.Required
	rec := &entry{item: item}
	rec.state.Store("starting")
	startCtx := ctx
	if optional {
		var cancel context.CancelFunc
		startCtx, cancel = context.WithTimeout(ctx, r.health.Timeout)
		defer cancel()
	}
	err := item.Start(startCtx)
	if err != nil && (!optional || (p.RejectStartError != nil && p.RejectStartError(err))) {
		return fmt.Errorf("start %s: %w", name, err)
	}
	rec.started.Store(err == nil)
	r.entries[name] = rec
	r.started = append(r.started, rec)
	check := rec.watch(log)
	if optional {
		if err != nil {
			rec.state.Store("unavailable")
			log.Warn("dependency unavailable", "dependency", name)
		}
		r.monitors = append(r.monitors, func() { r.monitor(check, err != nil) })
	} else {
		rec.state.Store("running")
		r.checks = append(r.checks, check)
	}
	return ctx.Err()
}

// begin 将调用登记与停止接收新调用互斥，执行用户代码时不持锁。
func (l *lifecycle) begin() bool {
	l.gate.Lock()
	defer l.gate.Unlock()
	if l.closed {
		return false
	}
	l.workers.Add(1)
	return true
}

// Close 等待后台任务、就绪检查和已进入的组件调用退出，逆序关闭所有成功启动的组件。
func (l *lifecycle) Close() (err error) {
	l.once.Do(func() {
		l.gate.Lock()
		l.closed = true
		l.gate.Unlock()
		for _, stop := range l.stops {
			stop()
		}
		l.workers.Wait()
		ctx, cancel := context.WithTimeout(context.Background(), l.health.CloseTimeout)
		defer cancel()
		for i := len(l.started) - 1; i >= 0; i-- {
			rec := l.started[i]
			if rec.started.Swap(false) {
				err = errors.Join(err, rec.item.Close(ctx))
			}
			rec.state.Store("stopped")
		}
	})
	return err
}
