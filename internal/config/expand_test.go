package config

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
)

func TestStructuredInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cfg.yaml")
	opts := Options{File: path}
	for _, key := range []string{"WEB_BFF_MYSQL_DSN", "WEB_BFF_MYSQL_ORDERS_DSN", "WEB_BFF_MYSQL_ORDERS_PASSWORD", "WEB_BFF_REDIS_PASSWORD", "GOZEN_PORT", "GOZEN_PASS"} {
		t.Setenv(key, "")
	}
	write(t, path, `mysql:
  default:
    username: dev
    database: sample
    port: "${GOZEN_PORT:-3307}"
    password: "${GOZEN_PASS:?需要密码}"
  orders:
    required: false
    host: "::1"
    username: orders
    database: orders
    parseTime: false
redis:
  password: "${GOZEN_PASS}"
  required: false
`)
	if _, err := LoadRuntime("web_bff", opts); err != nil {
		t.Fatal(err)
	}
	if _, err := Load("web_bff", opts); err == nil || !strings.Contains(err.Error(), "需要密码") {
		t.Fatal(err)
	}
	secret := "t@:/#${UNCHANGED}"
	t.Setenv("GOZEN_PASS", secret)
	t.Setenv("WEB_BFF_MYSQL_ORDERS_PASSWORD", "other")
	c, err := Load("web_bff", opts)
	if err != nil {
		t.Fatal(err)
	}
	db, err := mysql.ParseDSN(c.MySQL.DSN)
	if err != nil || db.Addr != "127.0.0.1:3307" || db.Passwd != secret || !db.ParseTime || !slices.Contains(c.LogSecrets(), secret) || !*c.MySQL.Required {
		t.Fatal("默认实例解析失败")
	}
	orders := c.MySQLInstances["orders"]
	other, err := mysql.ParseDSN(orders.DSN)
	if err != nil || other.Addr != "[::1]:3306" || other.Passwd != "other" || other.ParseTime || *orders.Required || *c.Redis.Required || c.Redis.Password != secret {
		t.Fatal("实例配置未隔离")
	}
	t.Setenv("GOZEN_PASS", "")
	t.Setenv("WEB_BFF_MYSQL_DSN", "tcp(localhost:3306)/legacy")
	c, err = Load("web_bff", opts)
	if err != nil || c.MySQL.DSN != "tcp(localhost:3306)/legacy" {
		t.Fatal(err)
	}
}

func TestFileExpansion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cfg.yaml")
	write(t, path, `name: "${GOZEN_MISSING:?missing}"
items: ["http://${GOZEN_HOST}/api", "${GOZEN_MISSING:-fallback}"]`)
	t.Setenv("GOZEN_MISSING", "")
	t.Setenv("GOZEN_HOST", "example.org")
	t.Setenv("CUSTOM_NAME", "literal${GOZEN_HOST}")
	var result struct {
		Name  string
		Items []string
	}
	err := LoadFile(path, &result, FileOptions{Defaults: map[string]any{"name": ""}, EnvPrefix: "CUSTOM"})
	if err != nil || result.Name != "literal${GOZEN_HOST}" || !slices.Equal(result.Items, []string{"http://example.org/api", "fallback"}) {
		t.Fatal(err)
	}
}

func TestCredentialReferences(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cfg.yaml")
	for _, body := range []string{"mysql: {password: private}", "mysql: {orders: {password: '${VAR:-private}'}}", "redis: {password: 'private${VAR}'}"} {
		write(t, path, body)
		if _, err := Load("web_bff", Options{File: path}); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("未拒绝或泄露明文凭据")
		}
	}
}

func TestClientAndReplicaConfiguration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cfg.yaml")
	opts := Options{File: path}
	t.Setenv("WEB_BFF_MYSQL_DSN", "tcp(localhost:3306)/sample")
	t.Setenv("WEB_BFF_MYSQL_COPY_DSN", "tcp(localhost:3307)/sample")
	t.Setenv("WEB_BFF_HTTP_CLIENT_PAYMENT_TIMEOUT", "4s")
	write(t, path, `mysql:
  default: {replicas: [copy]}
  copy: {required: false}
httpClient:
  default: {timeout: 7s}
  payment: {baseURL: "https://pay.example.org", timeout: 3s}
health: {interval: 13s}
`)
	cfg, err := Load("web_bff", opts)
	if err != nil {
		t.Fatal(err)
	}
	client := cfg.HTTPClientInstances["payment"]
	if client.Timeout.String() != "4s" || client.BaseURL != "https://pay.example.org" || cfg.HTTPClient.Timeout.String() != "7s" || cfg.Health.Interval.String() != "13s" || !slices.Equal(cfg.MySQL.Replicas, []string{"copy"}) {
		t.Fatal(client, cfg.Health)
	}
	for _, body := range []string{"mysql: {replicas: [default]}", "mysql: {replicas: [unknown]}", "httpClient: {baseURL: 'invalid'}", "health: {interval: 0s}", "cache: {jitter: -1s}"} {
		write(t, path, body)
		if _, err := Load("web_bff", opts); err == nil {
			t.Fatal(body)
		}
	}
}
func TestLocalExamples(t *testing.T) {
	for _, name := range []string{"web_bff", "app_bff"} {
		t.Setenv(strings.ToUpper(name)+"_MYSQL_DSN", "tcp(localhost:3306)/sample")
		if _, err := Load(name, Options{File: filepath.Join("../../configs", name, "local.example.yaml")}); err != nil {
			t.Fatal(err)
		}
	}
}
