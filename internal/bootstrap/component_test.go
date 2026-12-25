package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"gozen.com/framework/internal/bootstrap/providers"
	"gozen.com/framework/internal/config"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type testComponent struct {
	name   string
	events *[]string
	fail   bool
}

func (c testComponent) Name() string { return c.name }
func (c testComponent) Start(context.Context) error {
	*c.events = append(*c.events, "start "+c.name)
	if c.fail {
		return errors.New("启动失败")
	}
	return nil
}
func (c testComponent) Health(context.Context) error {
	*c.events = append(*c.events, "health "+c.name)
	return nil
}
func (c testComponent) Close(context.Context) error {
	*c.events = append(*c.events, "close "+c.name)
	return nil
}

func TestRollback(t *testing.T) {
	var events []string
	factory := func(name string, fail bool) Factory {
		return func(*Resources) Component { return testComponent{name, &events, fail} }
	}
	_, err := Open(t.Context(), "example", config.Config{}, slog.Default(), factory("a", false), factory("b", false), factory("c", true))
	if err == nil || !slices.Equal(events, []string{"start a", "start b", "start c", "close b", "close a"}) {
		t.Fatal(events, err)
	}
}

func TestComponentOrder(t *testing.T) {
	var events []string
	r, err := Open(t.Context(), "example", config.Config{}, slog.Default(), func(*Resources) Component { return testComponent{"a", &events, false} }, func(r *Resources) Component {
		if _, ok := Lookup[testComponent](r, "a"); !ok {
			t.Fatal("前置组件未就绪")
		}
		return testComponent{"b", &events, false}
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(events, []string{"start a", "start b", "health a", "health b", "close b", "close a"}) {
		t.Fatal(events)
	}
}

func TestProviders(t *testing.T) {
	var events []string
	provider := func(name string, deps ...string) Provider {
		return Provider{Name: name, DependsOn: deps, Factory: func(*Resources) Component { return testComponent{name, &events, false} }}
	}
	for _, ps := range [][]Provider{
		{provider("a", "b"), provider("b", "a")},
		{provider("a", "mysql.default")},
		{provider("cache")},
		{provider("a"), provider("a")},
	} {
		if _, err := OpenWithProviders(t.Context(), "test", config.Config{}, slog.Default(), ps); err == nil || len(events) != 0 {
			t.Fatal("应在启动前拒绝无效依赖图")
		}
	}
	r, err := OpenWithProviders(t.Context(), "test", config.Config{}, slog.Default(), []Provider{provider("b", "a"), provider("a", "cache")})
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Close(); err != nil || !slices.Equal(events, []string{"start a", "start b", "close b", "close a"}) {
		t.Fatal(events, err)
	}
}

func TestOptionalRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		log := slog.New(slog.NewTextHandler(&logs, nil))
		var calls atomic.Int32
		b := &providers.Unit{ID: "optional", Init: func(context.Context) error { return nil }, Ping: func(ctx context.Context) error {
			if calls.Add(1) <= 2 {
				return errors.New("offline")
			}
			return nil
		}}
		r, err := OpenWithProviders(t.Context(), "test", config.Config{}, log, []Provider{{Name: b.ID, Factory: func(*Resources) Component { return b }, Required: new(false)}})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		synctest.Wait()
		if err = r.Check(t.Context()); err != nil || calls.Load() != 1 {
			t.Fatal("可选组件影响就绪检查")
		}
		time.Sleep(11 * time.Second)
		synctest.Wait()
		if calls.Load() != 3 || strings.Count(logs.String(), "dependency unavailable") != 1 || strings.Count(logs.String(), "dependency recovered") != 1 {
			t.Fatal(logs.String())
		}
	})
}
func TestOptionalStartRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var tries atomic.Int32
		p := Provider{Name: "queue", Required: new(false), Factory: func(*Resources) Component {
			return &providers.Unit{ID: "queue", Init: func(context.Context) error {
				if tries.Add(1) == 1 {
					return errors.New("offline")
				}
				return nil
			}}
		}}
		cfg := config.Config{Health: config.Health{Interval: time.Second, Timeout: time.Second}}
		r, err := OpenWithProviders(t.Context(), "demo", cfg, slog.Default(), []Provider{p})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		if status, _ := r.Status("queue"); status != "unavailable" {
			t.Fatal(status)
		}
		if _, ok := Lookup[Component](r, "queue"); ok {
			t.Fatal("注册了未启动的组件")
		}
		time.Sleep(1500 * time.Millisecond)
		synctest.Wait()
		if status, _ := r.Status("queue"); status != "healthy" {
			t.Fatal(status)
		}
		if _, ok := Lookup[Component](r, "queue"); !ok {
			t.Fatal("重试后未注册组件")
		}
		if err = r.Close(); err != nil {
			t.Fatal(err)
		}
		if status, _ := r.Status("queue"); status != "stopped" || r.Check(t.Context()) == nil {
			t.Fatal(status)
		}
	})
}
