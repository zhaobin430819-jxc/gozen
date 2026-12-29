//go:build integration

package integration

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func address(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

type instance struct {
	t                           *testing.T
	exe, addr, file, alias, log string
	env                         []string
}

func newInstance(t *testing.T, dir, name string) *instance {
	t.Helper()
	addr := address(t)
	dir = filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	b := &instance{t: t, exe: filepath.Join(dir, name), addr: addr, file: filepath.Join(dir, "one.yaml"), alias: filepath.Join(dir, "two.yaml"), log: filepath.Join(dir, name+".log")}
	build := exec.Command("go", "build", "-o", b.exe, "../cmd/"+name)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	b.env = []string{"GIN_MODE=release"}
	for _, k := range []string{"MYSQL_DSN", "REDIS_ADDR", "REDIS_USERNAME", "REDIS_PASSWORD"} {
		b.env = append(b.env, strings.ToUpper(name)+"_"+k+"="+os.Getenv("INTEGRATION_"+k))
	}

	body := fmt.Sprintf("server:\n  addr: %s\n  startupTimeout: 5s\nruntime:\n  runDir: .\n", addr)
	for _, file := range []string{b.file, b.alias} {
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		cmd := b.command("stop", b.file, "--force")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("cleanup: %v %s", err, out)
		}
	})
	return b
}

func (b *instance) command(action, file string, args ...string) *exec.Cmd {
	cmd := exec.Command(b.exe, append([]string{action, "--config", file}, args...)...)
	cmd.Env = b.env
	return cmd
}

func (b *instance) run(action, file string, success bool) string {
	b.t.Helper()
	out, err := b.command(action, file).CombinedOutput()
	b.t.Logf("%s %s --config %s -> %s", filepath.Base(b.exe), action, filepath.Base(file), strings.TrimSpace(string(out)))
	if (err == nil) != success {
		logs, _ := os.ReadFile(b.log)
		b.t.Fatalf("%s: %v, logs: %s", action, err, logs)
	}
	return string(out)
}

func (b *instance) probe(path string, status int) string {
	b.t.Helper()
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + b.addr + path)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != status || !strings.Contains(string(data), `"timestamp":`) {
		b.t.Fatal(resp.StatusCode, string(data))
	}
	b.t.Log(path, resp.StatusCode, string(data))
	return resp.Header.Get("X-Request-ID")
}

func (b *instance) hello(method, path, body, expected string) {
	b.t.Helper()
	req, err := http.NewRequest(method, "http://"+b.addr+path, strings.NewReader(body))
	if err != nil {
		b.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 || !strings.Contains(string(data), expected) {
		b.t.Fatal(resp.StatusCode, string(data), err)
	}
	b.t.Log(path, resp.StatusCode, string(data))
}

func TestLifecycle(t *testing.T) {
	if os.Getenv("INTEGRATION_MYSQL_DSN") == "" || os.Getenv("INTEGRATION_REDIS_ADDR") == "" {
		t.Fatal("set INTEGRATION_MYSQL_DSN and INTEGRATION_REDIS_ADDR")
	}
	dir := t.TempDir()
	app := newInstance(t, dir, "app_bff")
	web := newInstance(t, dir, "web_bff")
	other := app.run("start", app.file, true)
	web.run("status", web.file, false)
	first := web.run("start", web.file, true)
	if web.run("status", web.alias, true) != first {
		t.Fatal("alternate config changed instance")
	}
	web.run("start", web.file, false)
	// PID 与锁持有者不一致时，必须在发送信号前拒绝停止请求。
	pidPath := filepath.Join(filepath.Dir(web.file), "web_bff.pid")
	realPID, err := os.ReadFile(pidPath)
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if err := os.WriteFile(pidPath, realPID, 0600); err != nil {
				t.Fatal(err)
			}
		}()
		if err := os.WriteFile(pidPath, []byte("2147483647"), 0600); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(web.run("stop", web.file, false), "lock owner") {
			t.Fatal("unverified PID")
		}
	}()
	web.probe("/healthz", 200)
	web.probe("/readyz", 200)
	web.hello("GET", "/api/web/v1/hello?name=Ada&lang=en", "", "Hello, Ada!")
	app.hello("POST", "/api/app/v1/hello", `{"name":"小明"}`, "你好，小明！")
	web.probe("/api/web/v1/hello?lang=fr", 400)
	web.probe("/api/web/v1/missing", 404)
	web.run("restart", web.alias, true)
	if web.run("status", web.file, true) == first {
		t.Fatal("PID did not change")
	}
	web.run("stop", web.alias, true)
	web.run("status", web.file, false)
	if !strings.Contains(web.run("stop", web.file, true), "not running") {
		t.Fatal("stop is not idempotent")
	}
	if app.run("status", app.file, true) != other {
		t.Fatal("app_bff was restarted")
	}
	app.probe("/readyz", 200)
	// 即使占用目标端口的服务健康，当前实例也必须启动失败。
	web.env = append(web.env, "WEB_BFF_SERVER_ADDR="+app.addr)
	web.run("start", web.file, false)
	web.run("status", web.file, false)
	app.probe("/healthz", 200)
	app.run("stop", app.file, true)
	app.env = append(app.env, "APP_BFF_REDIS_ADDR="+address(t))
	app.run("start", app.file, false)
	app.run("status", app.file, false)
}

// checkLogReload 验证同一进程内已有的访问日志器能切换级别。
func checkLogReload(t *testing.T, web, app *instance) {
	t.Helper()
	before := web.run("status", web.file, true)
	original, err := os.ReadFile(web.file)
	if err != nil {
		t.Fatal(err)
	}
	readLog := func(b *instance) string {
		data, err := os.ReadFile(b.log)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	waitFor := func(b *instance, event string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !strings.Contains(readLog(b), event) {
			if time.Now().After(deadline) {
				t.Fatalf("%s 未收到 %s", b.exe, event)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	access := func(b *instance) string {
		id := b.probe("/readyz", 200)
		if id == "" {
			t.Fatal("探针未返回请求标识")
		}
		return " request_id=" + id + " method=GET path=/readyz "
	}
	update := func(extra, event string) {
		tmp := web.file + ".tmp"
		if err := os.WriteFile(tmp, append(original, extra...), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, web.file); err != nil {
			t.Fatal(err)
		}
		waitFor(web, event)
	}
	update("log: {level: error}\n", "to=ERROR")
	update("log: {level: {}}\n", "invalid_configuration")
	suppressed := access(web)
	waitFor(app, access(app))
	update("", "to=INFO")
	waitFor(web, access(web))
	// 后续请求已落盘，再回查被过滤请求，避免把写入延迟当作过滤成功。
	if strings.Contains(readLog(web), suppressed) {
		t.Fatal("错误配置后 Web 访问日志未被过滤")
	}
	if web.run("status", web.file, true) != before {
		t.Fatal("日志恢复或进程标识异常")
	}
}

// TestStandalone 在不提供外部依赖的情况下运行两个真实进程。
func TestStandalone(t *testing.T) {
	dir := t.TempDir()
	web, app := newInstance(t, dir, "web_bff"), newInstance(t, dir, "app_bff")
	metrics := address(t)
	for _, b := range []*instance{web, app} {
		prefix := strings.ToUpper(filepath.Base(b.exe))
		b.env = []string{"GIN_MODE=release", prefix + "_MYSQL_ENABLED=false", prefix + "_REDIS_ENABLED=false"}
		if b == web {
			b.env = append(b.env, prefix+"_TELEMETRY_METRICS_ADDR="+metrics, prefix+"_DOCS_ENABLED=true", prefix+"_LOG_RELOAD_INTERVAL=1s")
		}
		b.run("start", b.file, true)
		b.probe("/readyz", 200)
		b.probe("/metrics", 404)
	}
	web.hello("GET", "/api/web/v1/hello?name=Ada&lang=en", "", "Hello, Ada!")
	app.hello("POST", "/api/app/v1/hello", "{}", "你好，世界！")
	client := http.Client{Timeout: 3 * time.Second}
	for path, want := range map[string]string{"/docs": "SwaggerUIBundle", "/docs/assets/swagger-ui.css": "swagger-ui", "/openapi.json": "/api/web/v1/hello/{lang}"} {
		resp, err := client.Get("http://" + web.addr + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || !strings.Contains(string(body), want) {
			t.Fatal(path, resp.StatusCode, err)
		}
		app.probe(path, 404)
	}
	resp, err := client.Get("http://" + metrics + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 || !strings.Contains(string(data), `http_requests_total{method="GET",route="/api/web/v1/hello",status="200"} 1`) {
		t.Fatal("指标不可用", err)
	}
	checkLogReload(t, web, app)
	// 只在 Web 启用业务中间件，确认真实进程组装顺序和双端隔离。
	web.env = append(web.env, "WEB_BFF_SESSION_ENABLED=true", "WEB_BFF_SESSION_REQUIRE_LOGIN=true",
		"WEB_BFF_RATE_LIMIT_ENABLED=true", "WEB_BFF_RATE_LIMIT_LIMIT=1",
		"WEB_BFF_STORAGE_ENABLED=true", "WEB_BFF_STORAGE_ROOT=objects")
	web.run("restart", web.file, true)
	web.probe("/api/web/v1/hello", 401)
	web.probe("/api/web/v1/hello", 429)
	web.probe("/healthz", 200)
	web.probe("/readyz", 200)
	if info, err := os.Stat(filepath.Join(filepath.Dir(web.file), "objects", "local", "web_bff")); err != nil || !info.IsDir() {
		t.Fatal("文件存储未在本端配置目录下创建", err)
	}
	app.hello("POST", "/api/app/v1/hello", "{}", "你好，世界！")
	for _, b := range []*instance{web, app} {
		b.env = []string{"GIN_MODE=release"}
		b.run("status", b.file, true)
		b.run("stop", b.file, true)
	}
}
