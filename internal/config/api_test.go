package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAPIConfiguration(t *testing.T) {
	file := filepath.Join(t.TempDir(), "api.yaml")
	for _, pair := range os.Environ() {
		key, _, _ := strings.Cut(pair, "=")
		if strings.HasPrefix(key, "WEB_BFF_") {
			t.Setenv(key, "")
		}
	}
	load := func(body string) (Config, error) {
		write(t, file, "mysql: {enabled: false}\nredis: {enabled: false}\n"+body)
		return Load("web_bff", Options{File: file})
	}
	cfg, err := load("")
	if err != nil || cfg.UsesAPIState() || cfg.Storage.Enabled || !cfg.Session.Secure || !cfg.Idempotency.RequireKey {
		t.Fatal(cfg, err)
	}
	for _, bad := range []string{
		"session: {enabled: true, ttl: 500ms}",
		"session: {enabled: true, cookieName: 'bad name'}",
		"session: {enabled: true, cookieName: 'test; Path=/'}",
		"env: Prod\nstorage: {enabled: true, root: objects}",
		"session: {enabled: true}\napiState: {driver: redis, namespace: example}",
		"session: {enabled: true}\napiState: {driver: auto}",
		"rateLimit: {enabled: true, limit: 0}",
		"rateLimit: {enabled: true, window: 10us}",
		"rateLimit: {enabled: true}\napiState: {maxEntries: 0}",
		"idempotency: {enabled: true, ttl: 9s}",
		"storage: {enabled: true}",
		"storage: {enabled: true, root: objects, maxBytes: -1}",
		"session: {requireLoginn: true}",
	} {
		if _, err := load(bad); err == nil {
			t.Errorf("未拒绝 %q", bad)
		}
	}
	if _, err := load("env: Prod"); err != nil {
		t.Fatal("关闭存储时应兼容原有环境名", err)
	}
	t.Setenv("WEB_BFF_SESSION_COOKIE_NAME", "shop.session-1")
	t.Setenv("WEB_BFF_RATE_LIMIT_ENABLED", "true")
	t.Setenv("WEB_BFF_RATE_LIMIT_WINDOW", "2s")
	t.Setenv("WEB_BFF_API_STATE_DRIVER", "redis")
	t.Setenv("WEB_BFF_API_STATE_INSTANCE", "session")
	t.Setenv("WEB_BFF_SESSION_REQUIRE_LOGIN", "true")
	t.Setenv("WEB_BFF_IDEMPOTENCY_REQUIRE_KEY", "false")
	write(t, file, `mysql: {enabled: false}
redis: {session: {enabled: true}}
session: {enabled: true}
idempotency: {enabled: true}
storage: {enabled: true, root: objects}
`)
	if _, err = Load("web_bff", Options{File: file}); err == nil {
		t.Fatal("共享 Redis 缺少命名空间")
	}
	t.Setenv("WEB_BFF_API_STATE_NAMESPACE", "demo")
	cfg, err = Load("web_bff", Options{File: file})
	if err != nil || cfg.SessionCookieName("web_bff") != "shop.session-1" || !cfg.Session.RequireLogin || !cfg.RateLimit.Enabled || cfg.RateLimit.Window != 2*time.Second || cfg.Idempotency.RequireKey || cfg.APIState.Instance != "session" || cfg.Storage.MaxBytes != 8<<20 {
		t.Fatal(cfg, err)
	}
}
