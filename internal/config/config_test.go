package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, file, body string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	first, second := filepath.Join(dir, "one.yaml"), filepath.Join(dir, "two.yaml")
	write(t, first, "server:\n  addr: localhost:1111\n")
	write(t, second, "server:\n  addr: localhost:2222\nruntime:\n  pidFile: state/test.pid\n")
	t.Setenv("WEB_BFF_MYSQL_DSN", "tcp(localhost:3306)/sample")
	t.Setenv("WEB_BFF_CONFIG", first)
	t.Setenv("WEB_BFF_ENV", "stage")
	t.Setenv("WEB_BFF_SERVER_ADDR", "")
	c, err := Load("web_bff", Options{})
	if err != nil || c.Server.Addr != "localhost:1111" || c.Env != "stage" || c.Log.Format != "json" {
		t.Fatal(err)
	}
	opts := Options{File: second, Env: "local"}
	c, err = Load("web_bff", opts)
	if err != nil || c.Server.Addr != "localhost:2222" || c.Env != "local" || c.Runtime.PIDFile != filepath.Join(dir, "state/test.pid") {
		t.Fatal(err)
	}
	t.Setenv("WEB_BFF_SERVER_ADDR", "localhost:4444")
	t.Setenv("WEB_BFF_REDIS_PASSWORD", "test-only")
	t.Setenv("WEB_BFF_SERVER_SHUTDOWN_TIMEOUT", "9s")
	c, err = Load("web_bff", opts)
	if err != nil || c.Server.Addr != "localhost:4444" || c.Server.ShutdownTimeout.String() != "9s" || c.Redis.Password != "test-only" || c.Server.Prefix != "/api/web/v1" {
		t.Fatal(err)
	}
}

func TestInvalidConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.yaml")
	t.Setenv("WEB_BFF_MYSQL_DSN", "")
	write(t, path, "{}")
	opts := Options{File: path}
	if _, err := Load("web_bff", opts); err == nil || !strings.Contains(err.Error(), "MYSQL_DSN") {
		t.Fatal(err)
	}
	t.Setenv("WEB_BFF_MYSQL_DSN", "tcp(localhost:3306)/sample")
	for _, body := range []string{
		"banner: {enabled: invalid}", "banner: {text: unsupported}",
		"unknown: {source: invalid}",
		"mysql: {dsn: test-secret}", "redis: {password: test-secret}",
		"server: {shutdownTimeout: 0s}", "mysql: {maxOpen: -1}", "server: {typo: 10}",
		"cors: {enabled: true, credentials: true, origins: ['*']}",
	} {
		write(t, path, body)
		if _, err := Load("web_bff", opts); err == nil || strings.Contains(err.Error(), "test-secret") {
			t.Errorf("invalid input %s: %v", body, err)
		}
	}
}

func TestBannerConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dev.yaml")
	t.Setenv("APP_BFF_MYSQL_ENABLED", "false")
	t.Setenv("APP_BFF_REDIS_ENABLED", "false")
	t.Setenv("APP_BFF_BANNER_ENABLED", "")
	check := func(want bool) {
		t.Helper()
		c, err := Load("app_bff", Options{File: path})
		if err != nil || c.Banner.Enabled != want {
			t.Fatalf("banner.enabled 应为 %t，得到 %t，错误 %v", want, c.Banner.Enabled, err)
		}
	}
	write(t, path, "{}")
	check(true)
	write(t, filepath.Join(dir, "shared.yaml"), "banner: {enabled: false}")
	write(t, path, "includes: [shared.yaml]")
	check(false)
	t.Setenv("APP_BFF_BANNER_ENABLED", "true")
	check(true)
}

func TestEnvironmentFiles(t *testing.T) {
	t.Chdir("../..")
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	addresses := make(map[string]string)
	for _, name := range []string{"web_bff", "app_bff"} {
		prefix := strings.ToUpper(name) + "_"
		for _, key := range []string{"CONFIG", "SERVER_ADDR", "RUNTIME_RUN_DIR", "RUNTIME_PID_FILE", "RUNTIME_LOG_FILE"} {
			t.Setenv(prefix+key, "")
		}
		t.Setenv(prefix+"MYSQL_DSN", "tcp(localhost:3306)/sample")
		t.Setenv(prefix+"ENV", "test")
		for _, env := range []string{"dev", "test", "prod"} {
			opts := Options{Env: env}
			if env == "test" {
				// 未传 --env 时，使用当前 BFF 的环境变量。
				opts.Env = ""
			}
			c, err := Load(name, opts)
			if err != nil {
				t.Fatal(err)
			}
			want := filepath.Join(root, "configs", name, env+".yaml")
			if c.File != want || c.Env != env {
				t.Fatalf("配置选择错误，得到 %s (%s)，期望 %s", c.File, c.Env, want)
			}
			dir := filepath.Join(root, "run", name, env)
			if c.Runtime.RunDir != dir || c.Runtime.PIDFile != filepath.Join(dir, name+".pid") || c.Runtime.LogFile != filepath.Join(dir, name+".log") {
				t.Fatalf("%s 的运行目录不匹配", c.File)
			}
			if other, ok := addresses[c.Server.Addr]; ok {
				t.Fatalf("%s 和 %s 使用相同监听地址", c.File, other)
			}
			addresses[c.Server.Addr] = c.File
			// 显式选择文件时，检查 YAML 自身的环境名，避免被参数或环境变量掩盖。
			t.Setenv(prefix+"ENV", "")
			fromFile, err := Load(name, Options{File: want})
			if err != nil || fromFile.Env != env {
				t.Fatalf("%s 声明的环境应为 %s，得到 %s，错误 %v", want, env, fromFile.Env, err)
			}
			t.Setenv(prefix+"ENV", "test")
		}
	}
}

func TestGeneratedBFFConfig(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "admin.yaml")
	write(t, file, "mysql: {enabled: false}\nredis: {enabled: false}\n")
	opts := Options{File: file}
	for _, pair := range os.Environ() {
		key, _, _ := strings.Cut(pair, "=")
		if strings.HasPrefix(key, "ADMIN_BFF_") {
			t.Setenv(key, "")
		}
	}
	t.Setenv("ADMIN_BFF_RUNTIME_RUN_DIR", dir)
	if _, err := Load("admin_bff", opts); err == nil || !strings.Contains(err.Error(), "server.addr") {
		t.Fatalf("遗漏新端地址应报错，得到 %v", err)
	}
	t.Setenv("ADMIN_BFF_SERVER_ADDR", "127.0.0.1:8182")
	t.Setenv("WEB_BFF_SERVER_ADDR", "127.0.0.1:9999")
	cfg, err := Load("admin_bff", opts)
	if err != nil || cfg.Server.Prefix != "/api/admin/v1" || cfg.Server.Addr != "127.0.0.1:8182" {
		t.Fatal(cfg.Server, err)
	}
	rt, err := LoadRuntime("admin_bff", opts)
	if err != nil || rt.Runtime.PIDFile != filepath.Join(dir, "admin_bff.pid") || cfg.Runtime != rt.Runtime {
		t.Fatal(rt.Runtime, err)
	}
	for _, name := range []string{"../web_bff", "web_bff/../app_bff", "Admin_bff", "admin", "0_bff", "_bff", "a-b_bff", "foo_bff\n"} {
		if _, err := LoadRuntime(name, opts); err == nil {
			t.Errorf("接受了非法端名 %q", name)
		}
	}
}
