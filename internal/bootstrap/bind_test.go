package bootstrap

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"gozen.com/framework/internal/bootstrap/providers"
	"gozen.com/framework/internal/config"
)

type sender interface {
	Send() error
}

type queue struct {
	*providers.Unit
	sent int
}

func (q *queue) Send() error {
	q.sent++
	return nil
}

func TestBoundConsumerRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var starts, checks int
		q := &queue{Unit: &providers.Unit{ID: "queue", Init: func(ctx context.Context) error {
			starts++
			if starts == 1 {
				<-ctx.Done()
				return ctx.Err()
			}
			return nil
		}, Ping: func(context.Context) error {
			checks++
			if checks == 2 {
				return errors.New("离线")
			}
			return nil
		}}}
		var send func() error
		consumer := Provider{Name: "consumer", DependsOn: []string{"queue"}, Factory: func(r *Resources) Component {
			use, ok := Bind[sender](r, "queue")
			if !ok {
				t.Fatal("应能绑定首次启动超时的组件")
			}
			send = func() error {
				return use(sender.Send)
			}
			return &providers.Unit{ID: "consumer", Init: func(context.Context) error {
				if !errors.Is(send(), ErrUnavailable) {
					t.Fatal("依赖未恢复时应降级")
				}
				return nil
			}}
		}}
		cfg := config.Config{Health: config.Health{Interval: time.Second, Timeout: time.Second}}
		r, err := OpenWithProviders(t.Context(), "test", cfg, slog.Default(), []Provider{
			consumer, {Name: "queue", Required: new(false), Factory: func(*Resources) Component { return q }},
		})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		if _, ok := Bind[sender](r, "consumer"); ok {
			t.Fatal("接口不匹配")
		}
		if _, ok := Bind[sender](r, "absent"); ok {
			t.Fatal("组件未注册")
		}
		synctest.Wait()
		for _, want := range []error{nil, ErrUnavailable, nil} {
			time.Sleep(time.Second)
			synctest.Wait()
			if got := send(); !errors.Is(got, want) {
				t.Fatalf("调用返回 %v，期望 %v", got, want)
			}
		}
		if starts != 2 || checks != 3 || q.sent != 2 {
			t.Fatal(starts, checks, q.sent)
		}
	})
}

func TestCloseWaitsForBoundCallAndProbe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var stopped, probeDone bool
		q := &providers.Unit{ID: "queue", Init: func(context.Context) error { return nil },
			Ping: func(ctx context.Context) error {
				if probeDone {
					return nil
				}
				<-ctx.Done()
				time.Sleep(time.Second)
				probeDone = true
				return ctx.Err()
			},
			Shutdown: func(ctx context.Context) error {
				time.Sleep(7 * time.Second)
				stopped = true
				return ctx.Err()
			},
		}
		cfg := config.Config{Health: config.Health{Timeout: 2 * time.Second, CloseTimeout: 8 * time.Second}}
		r, err := OpenWithProviders(t.Context(), "test", cfg, slog.Default(), []Provider{
			{Name: "queue", Required: new(false), Factory: func(*Resources) Component { return q }},
		})
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		use, ok := Bind[Component](r, "cache")
		if !ok {
			t.Fatal("未绑定必需组件")
		}
		release := make(chan struct{})
		result := make(chan error, 1)
		go func() {
			result <- use(func(Component) error {
				<-release
				return context.Canceled
			})
		}()
		synctest.Wait()
		done := make(chan error, 1)
		go func() { done <- r.Close() }()
		synctest.Wait()
		if use(func(Component) error { return nil }) != ErrUnavailable {
			t.Fatal("关闭期间接受了新调用")
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if !probeDone || stopped {
			t.Fatal("应先停止探测并等待调用退出")
		}
		close(release)
		if <-result != context.Canceled {
			t.Fatal("调用错误未透传")
		}
		start := time.Now()
		if err := <-done; err != nil || !stopped || time.Since(start) != 7*time.Second {
			t.Fatal("组件关闭预算被提前消耗", err)
		}
	})
}

func TestCloseDuringStartRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		starts, closes := 0, 0
		q := &providers.Unit{
			ID: "queue",
			Init: func(ctx context.Context) error {
				starts++
				if starts == 1 {
					return errors.New("离线")
				}
				// 模拟启动刚完成就收到停机信号，已创建的资源仍须回收。
				<-ctx.Done()
				return nil
			},
			Ping: func(context.Context) error {
				t.Error("停机取消启动重试后不应再探测")
				return nil
			},
			Shutdown: func(context.Context) error {
				closes++
				return nil
			},
		}
		cfg := config.Config{Health: config.Health{Interval: time.Second}}
		r, err := OpenWithProviders(t.Context(), "test", cfg, slog.Default(), []Provider{
			{Name: q.ID, Required: new(false), Factory: func(*Resources) Component { return q }},
		})
		if err != nil {
			t.Fatal(err)
		}
		use, ok := Bind[Component](r, q.ID)
		if !ok {
			t.Fatal("应能绑定离线组件")
		}
		synctest.Wait()
		time.Sleep(time.Second)
		synctest.Wait()
		if err := r.Close(); err != nil || starts != 2 || closes != 1 {
			t.Fatal(starts, closes, err)
		}
		if use(func(Component) error { return nil }) != ErrUnavailable {
			t.Fatal("关闭后不应重新上线")
		}
	})
}
