package bootstrap

import (
	"context"
	"errors"
	"gozen.com/framework/internal/bootstrap/providers"
	"log/slog"
	"slices"
	"testing"

	"gozen.com/framework/internal/config"
)

type stub struct {
	name     string
	events   *[]string
	closeErr error
}

func (s stub) Ping(context.Context) error { *s.events = append(*s.events, "ping "+s.name); return nil }
func (s stub) Close() error               { *s.events = append(*s.events, "close "+s.name); return s.closeErr }

func TestResources(t *testing.T) {
	r, err := Open(t.Context(), "test", config.Config{}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r.MySQL(); ok {
		t.Fatal("未启用的数据库不应可用")
	}
	if _, ok := r.Redis(); ok {
		t.Fatal("未启用的缓存不应可用")
	}
	if err = r.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	var events []string
	failure := errors.New("关闭失败")
	for _, item := range []stub{{"first", &events, nil}, {"second", &events, failure}} {
		b := &providers.Unit{ID: item.name, Init: func(context.Context) error { return nil }, Ping: item.Ping, Shutdown: func(context.Context) error { return item.Close() }}
		if err := r.start(t.Context(), slog.Default(), Provider{Name: b.ID, Factory: func(*Resources) Component { return b }}); err != nil {
			t.Fatal(err)
		}
	}
	if err = r.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = r.Close(); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(events, []string{"ping first", "ping second", "close second", "close first"}) {
		t.Fatal(events)
	}
}
func TestNamedHTTP(t *testing.T) {
	c := config.Config{HTTPClientInstances: map[string]config.HTTPClient{"payments": {BaseURL: "https://example.org/"}}}
	r, err := Open(t.Context(), "demo", c, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	primary, ok := r.HTTP()
	payments, found := r.HTTP("payments")
	if !ok || !found || primary != r.HTTPClient || payments == primary {
		t.Fatal("出站连接池未隔离")
	}
	if _, ok := r.HTTP("unknown"); ok {
		t.Fatal("不存在的客户端不应回退默认实例")
	}
	if _, ok := r.Status("httpclient.payments"); !ok {
		t.Fatal("命名客户端未进入生命周期管理")
	}
}
