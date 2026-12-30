package worker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConfig(t *testing.T) {
	for _, pair := range os.Environ() {
		key, _, _ := strings.Cut(pair, "=")
		if strings.HasPrefix(key, "WORKER_") {
			t.Setenv(key, "")
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "worker.yaml")
	write := func(raw string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("namespace: demo\n"+raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []string{"unknown: true", "concurrency: 0", "maxAttempts: -1", "lease: 0s", "retryDelay: -1s", "taskTimeout: 0s", "drainTimeout: 0s", "redis: {password: plaintext}", "redis: {addr: 'localhost:0'}", "schedules: [{name: demo, spec: invalid, kind: hello}]"} {
		write(s)
		if _, err := LoadConfig(path); err == nil {
			t.Errorf("配置未拒绝 %q", s)
		}
	}
	write("schedules:\n  - name: greeting\n    spec: '@every 2s'\n    kind: hello\n    payload: '{}'\n")
	t.Setenv("WORKER_CONCURRENCY", "7")
	t.Setenv("WORKER_REDIS_ADDR", "127.0.0.1:6412")
	cfg, err := LoadConfig(path)
	if err != nil || cfg.Concurrency != 7 || cfg.Redis.Addr != "127.0.0.1:6412" || len(cfg.Schedules) != 1 || cfg.Retention != 24*time.Hour {
		t.Fatal(cfg, err)
	}
	if !cfg.Banner.Enabled {
		t.Fatal("未配置时应默认开启启动横幅")
	}
	write("banner: {enabled: false}\n")
	cfg, err = LoadConfig(path)
	if err != nil || cfg.Banner.Enabled {
		t.Fatal("关闭启动横幅失败", err)
	}
}

func TestSchedule(t *testing.T) {
	entry := Schedule{Name: "hourly", Kind: "hello", Spec: "0 * * * *"}
	for _, spec := range []string{"", "@every 0s", "@every 1500ms", "@every -2s", "TZ=UTC", "0 0 31 2 *", "60 * * * *"} {
		e := entry
		e.Spec = spec
		if _, err := plans([]Schedule{e}); err == nil {
			t.Fatal(spec)
		}
	}
	if _, err := plans([]Schedule{entry, entry}); err == nil {
		t.Fatal("允许重复计划名")
	}
	out, err := plans([]Schedule{entry, {Name: "every", Kind: "hello", Spec: "@every 10s"}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 14, 59, 52, 0, time.UTC)
	want := now.Add(8 * time.Second)
	for _, p := range out {
		p.next = p.schedule.Next(now)
		if !p.next.Equal(want) || !p.schedule.Next(now.Add(time.Second)).Equal(want) {
			t.Fatalf("时刻未对齐: %v", p.next)
		}
		first := p.task()
		p.next = p.schedule.Next(want)
		if first.ID == p.task().ID || string(first.Payload) != "{}" {
			t.Fatal(first)
		}
	}
}

func TestWorkerCronSyntax(t *testing.T) {
	for _, spec := range []string{"0 *-17 * * 1-5", "1,,2 * * * *", "0 0 , * MON", "* * * * *-11",
		",1 * * * *", "1 * * * MON,", "0 0 ?-3 * *", "1-*/2 * * * *", "0 0 * * MON-FRI/0", "0 0 * FOO *"} {
		if _, err := plans([]Schedule{{Name: "bad", Kind: "demo", Spec: spec}}); err == nil {
			t.Errorf("错误接受计划 %q", spec)
		}
	}
	for _, spec := range []string{"*/5 8-17/2 * JAN,MAR MON-FRI", "0,30 0 ? * MON", "5/10 0 1-15 * ?", "@every 10s"} {
		if _, err := plans([]Schedule{{Name: "valid", Kind: "demo", Spec: spec}}); err != nil {
			t.Errorf("有效计划 %q: %v", spec, err)
		}
	}
}

func TestInvoke(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	ok := func(context.Context, Task) error { return nil }
	failed := func(context.Context, Task) error { return errors.New("业务错误") }
	crash := func(context.Context, Task) error { panic("异常") }
	for _, tc := range []struct {
		ctx    context.Context
		fn     Handler
		reason string
	}{
		{t.Context(), ok, ""}, {ctx, ok, "timeout"}, {t.Context(), failed, "handler_error"}, {t.Context(), crash, "panic"}, {t.Context(), nil, "unknown_handler"},
	} {
		if got := invoke(tc.ctx, tc.fn, Task{}); got != tc.reason {
			t.Fatalf("处理结果 %q，期望 %q", got, tc.reason)
		}
	}
	for _, task := range []Task{{}, {ID: "1", Kind: "hello", Payload: []byte("{")}, {ID: "*", Kind: "hello", Payload: []byte("{}")}, {ID: "1", Kind: "hello", Payload: []byte(strings.Repeat(" ", 1<<16) + "{}")}} {
		if task.validate() == nil {
			t.Fatal("未拒绝无效任务")
		}
	}
}
