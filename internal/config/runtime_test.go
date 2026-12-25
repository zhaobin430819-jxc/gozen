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
	if err != nil || c.MySQL.Enabled || c.Redis.Enabled || c.Runtime.StopTimeout != 17*time.Second {
		t.Fatal(err)
	}

	write(t, f, "server: {shutdownTimeout: 8s}\nruntime: {pidFile: custom.pid}")
	c, err = LoadRuntime("web_bff", opts)
	if err != nil || c.Runtime.StopTimeout != 13*time.Second || c.Runtime.PIDFile != filepath.Join(filepath.Dir(f), "custom.pid") {
		t.Fatal(err, c.Runtime)
	}
	write(t, f, "runtime: {stopTimeout: 5s}")
	if _, err = LoadRuntime("web_bff", opts); err == nil {
		t.Fatal("停止期限过短")
	}
}
