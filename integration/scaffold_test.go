//go:build scaffold

package integration

import (
	"bytes"
	"encoding/json"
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

// 只把编译后的命令带到临时目录。禁用工作区，确保生成项目可以独立编译和运行。
func TestGeneratedProject(t *testing.T) {
	dir := t.TempDir()
	cli := filepath.Join(dir, "gozen")
	project := filepath.Join(dir, "shop")
	if err := os.Mkdir(project, 0755); err != nil {
		t.Fatal(err)
	}
	run := func(where, program string, args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), program, args...)
		cmd.Dir = where
		cmd.Env = append(os.Environ(), "GOWORK=off")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s %v 失败: %v\n%s", program, args, err, out)
		}
	}
	run("..", "go", "build", "-o", cli, "./cmd/gozen")
	t.Run("嵌入文件隔离", testEmbeddedFiles)
	t.Run("并发端口分配", func(t *testing.T) { testConcurrentBFFs(t, cli) })
	run(project, cli, "init", "example.com/shop/v2")
	run(project, cli, "module", "order")
	run(project, cli, "bff", "admin", "--module", "order")
	run(project, cli, "middleware", "audit", "--shared")
	run(project, cli, "middleware", "audit", "--bff", "admin")
	run(project, cli, "bff", "ops_bff")
	registerTestMiddleware(t, project)
	t.Run("模型生成参数", func(t *testing.T) { testModelCommand(t, project) })
	run(project, "go", "mod", "tidy", "-diff")
	// 只检查生成项目的更新入口，下载和替换流程由工具的离线测试覆盖。
	run(project, "make", "-n", "update-ip2region")
	// 外层 Make 可能指定发布版本的 BIN_DIR，临时项目应始终使用自身的 bin 目录。
	run(project, "make", "BIN_DIR=bin", "lint", "build", "test")
	worker := exec.CommandContext(t.Context(), filepath.Join(project, "bin", "worker"), "config", "validate", "--env", "dev")
	worker.Dir, worker.Env = project, []string{}
	if out, err := worker.CombinedOutput(); err != nil {
		t.Fatalf("生成项目的 Worker 配置校验失败: %v %s", err, out)
	}

	start := func(name, env string) string {
		t.Helper()
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := listener.Addr().String()
		if err := listener.Close(); err != nil {
			t.Fatal(err)
		}
		manage := func(action string) error {
			cmd := exec.Command(filepath.Join(project, "bin", name), action, "--env", env)
			cmd.Dir = project
			cmd.Env = []string{"GIN_MODE=release", strings.ToUpper(name) + "_SERVER_ADDR=" + addr}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Logf("%s %s %s", name, action, out)
				return err
			}
			return nil
		}
		if err := manage("start"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := manage("stop"); err != nil {
				t.Error(err)
			}
		})
		if err := manage("status"); err != nil {
			t.Fatal(err)
		}
		return "http://" + addr
	}
	client := http.Client{Timeout: 5 * time.Second}
	get := func(url string, want int) []byte {
		t.Helper()
		res, err := client.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s 状态 %d，期望 %d，错误 %v，内容 %s", url, res.StatusCode, want, err, body)
		}
		return body
	}

	web := start("web_bff", "dev")
	app := start("app_bff", "dev")
	admin := start("admin_bff", "dev")
	ops := start("ops_bff", "prod")
	for _, base := range []string{web, app, admin, ops} {
		get(base+"/healthz", 200)
		get(base+"/readyz", 200)
	}
	for _, tc := range []struct {
		url           string
		shared, local bool
	}{
		{web + "/api/web/v1/hello", true, false},
		{admin + "/api/admin/v1/order/1", true, true},
		{ops + "/api/ops/v1/hello", false, false},
		{admin + "/healthz", false, false},
	} {
		res, err := client.Get(tc.url)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 || (res.Header.Get("X-Shared") == "1") != tc.shared || (res.Header.Get("X-Local") == "1") != tc.local {
			t.Fatal("中间件作用域不符", tc.url, res.StatusCode, res.Header)
		}
	}
	get(app+"/openapi.json", 200)
	get(app+"/api/admin/v1/order/1", 404)
	get(web+"/api/admin/v1/order/1", 404)
	get(admin+"/api/web/v1/hello", 404)
	get(ops+"/api/ops/v1/hello", 200)
	get(ops+"/docs", 404)
	get(ops+"/openapi.json", 404)
	if !bytes.Contains(get(admin+"/docs", 200), []byte("/openapi.json")) {
		t.Fatal("文档页面未加载接口描述")
	}
	get(admin+"/docs/assets/swagger-ui.css", 200)
	var doc struct {
		Info  struct{ Title string }
		Paths map[string]map[string]any
	}
	if err := json.Unmarshal(get(admin+"/openapi.json", 200), &doc); err != nil || doc.Info.Title != "admin_bff" || doc.Paths["/api/admin/v1/order/{id}"]["get"] == nil {
		t.Fatal("第三端接口文档不符", doc, err)
	}
	var detail struct {
		Code int
		Data struct {
			ID   int64
			Name string
		}
	}
	if err := json.Unmarshal(get(admin+"/api/admin/v1/order/1", 200), &detail); err != nil || detail.Code != 0 || detail.Data.ID != 1 || detail.Data.Name != "示例记录" {
		t.Fatal("模块接入失败", detail, err)
	}
	get(admin+"/api/admin/v1/order/0", 400)
	get(admin+"/api/admin/v1/order/2", 404)
}
