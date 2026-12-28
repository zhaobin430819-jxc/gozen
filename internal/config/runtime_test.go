package config

import (
	"path/filepath"
	"testing"
	"time"
)

func TestOptionalResources(t *testing.T) {
	f := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("WEB_BFF_MYSQL_DSN", "")
	opts := Options{File: f}
	write(t, f, "mysql: {enabled: false}\nredis: {enabled: false}\n")
	c, err := Load("web_bff", opts)
	if err != nil || c.MySQL.Enabled || c.Redis.Enabled || c.Runtime.StopTimeout != 21*time.Second {
		t.Fatal(err)
	}

	write(t, f, "server: {shutdownTimeout: 8s}\nruntime: {pidFile: custom.pid}")
	c, err = LoadRuntime("web_bff", opts)
	if err != nil || c.Runtime.StopTimeout != 17*time.Second || c.Runtime.PIDFile != filepath.Join(filepath.Dir(f), "custom.pid") {
		t.Fatal(err, c.Runtime)
	}
	write(t, f, "runtime: {stopTimeout: 5s}")
	if _, err = LoadRuntime("web_bff", opts); err == nil {
		t.Fatal("停止期限过短")
	}
}

func TestStopBudget(t *testing.T) {
	opts := Options{File: filepath.Join(t.TempDir(), "prod.yaml")}
	t.Setenv("CLOSE_LIMIT", "8s")
	t.Setenv("WEB_BFF_HEALTH_TIMEOUT", "3s")
	write(t, opts.File, "mysql: {enabled: false}\nredis: {enabled: false}\nhealth: {closeTimeout: '${CLOSE_LIMIT}'}")
	for _, load := range []func(string, Options) (Config, error){Load, LoadRuntime} {
		t.Setenv("WEB_BFF_RUNTIME_STOP_TIMEOUT", "0s")
		c, err := load("web_bff", opts)
		if err != nil || c.Runtime.StopTimeout != 28*time.Second {
			t.Fatal(c.Runtime, err)
		}
		t.Setenv("WEB_BFF_RUNTIME_STOP_TIMEOUT", "27s")
		if _, err = load("web_bff", opts); err == nil {
			t.Fatal("未拒绝短预算")
		}
		t.Setenv("WEB_BFF_RUNTIME_STOP_TIMEOUT", "28s")
		if _, err = load("web_bff", opts); err != nil {
			t.Fatal("应接受等于预算的显式值", err)
		}
	}
}

func TestRuntimeInvalidBudget(t *testing.T) {
	opts := Options{File: filepath.Join(t.TempDir(), "prod.yaml")}
	write(t, opts.File, "mysql: {dsn: '${MISSING_DSN:?缺少凭据}'}")
	t.Setenv("MISSING_DSN", "")
	t.Setenv("WEB_BFF_RUNTIME_STOP_TIMEOUT", "60s")
	for _, invalid := range []string{"0s", "-1s", "9223372036854775807ns"} {
		t.Setenv("WEB_BFF_HEALTH_CLOSE_TIMEOUT", invalid)
		if _, err := LoadRuntime("web_bff", opts); err == nil {
			t.Fatal("应拒绝无效的关闭时限", invalid)
		}
	}
	t.Setenv("WEB_BFF_HEALTH_CLOSE_TIMEOUT", "8s")
	c, err := LoadRuntime("web_bff", opts)
	if err != nil || c.Runtime.StopTimeout != time.Minute {
		t.Fatal("管理命令应保留更长时限且无需数据库凭据", err)
	}
}
