package config

import (
	"path/filepath"
	"testing"
	"time"
)

func TestLayers(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "base.yaml"), filepath.Join(dir, "app.yaml")
	write(t, a, "server: {prefix: /test, addr: 'localhost:2222'}\nmysql: {default: {enabled: false}, order: {maxOpen: 20}}\nredis: {session: {db: 2}}")
	write(t, b, "includes: [base.yaml]\nserver: {addr: 'localhost:3333'}\ncache: {driver: redis, instance: session}")
	t.Setenv("WEB_BFF_MYSQL_ORDER_DSN", "tcp(localhost:3306)/orders")
	t.Setenv("WEB_BFF_MYSQL_ORDER_MAX_OPEN", "31")
	c, err := Load("web_bff", Options{File: b})
	if err != nil {
		t.Fatal(err)
	}
	m := c.MySQLInstances["order"]
	if m.MaxOpen != 31 || m.QueryTimeout != 3*time.Second || m.DSN == "" || c.RedisInstances["session"].DB != 2 || c.Redis.Enabled || c.Server.Prefix != "/test" || c.Server.Addr != "localhost:3333" {
		t.Fatal("合并配置错误")
	}
	write(t, b, "includes: [app.yaml]")
	if _, err = Load("web_bff", Options{File: b}); err == nil {
		t.Fatal("循环引用")
	}
	write(t, b, "mysql: {order: {dsn: hidden}}")
	if _, err = Load("web_bff", Options{File: b}); err == nil {
		t.Fatal("禁止明文凭据")
	}
	write(t, b, "limit: 3")
	var custom struct{ Limit int }
	t.Setenv("SMS_LIMIT", "5")
	if err = LoadFile(b, &custom, FileOptions{EnvPrefix: "SMS", Defaults: map[string]any{"limit": 1}}); err != nil || custom.Limit != 5 {
		t.Fatal(err)
	}
}

func TestNamedOverrides(t *testing.T) {
	path := filepath.Join(t.TempDir(), "instances.yaml")
	write(t, path, "mysql: {default: {enabled: true}, orders: {enabled: true}}\nredis: {default: {enabled: true}, session: {enabled: true}}")
	t.Setenv("APP_BFF_MYSQL_DSN", "tcp(localhost:3306)/main")
	t.Setenv("APP_BFF_MYSQL_ORDERS_DSN", "tcp(localhost:3306)/orders")
	t.Setenv("APP_BFF_REDIS_SESSION_ADDR", "localhost:6380")
	t.Setenv("APP_BFF_REDIS_SESSION_PASSWORD", "example-only")
	cfg, err := Load("app_bff", Options{File: path})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MySQL.DSN == cfg.MySQLInstances["orders"].DSN || cfg.RedisInstances["session"].Password != "example-only" || cfg.RedisInstances["session"].Addr != "localhost:6380" || !cfg.Redis.Enabled {
		t.Fatal("实例配置未隔离")
	}
}
