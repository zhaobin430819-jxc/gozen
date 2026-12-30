//go:build scaffold

package integration

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"go.yaml.in/yaml/v3"
	"gozen.com/framework"
)

// 在临时源码副本加入忽略文件。既要检查生成目录，也要检查可独立分发的命令本身。
func testEmbeddedFiles(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "source")
	if err := os.CopyFS(src, gozen.Skeleton); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"cmd/gozen", "internal/scaffold", "internal/tooling"} {
		if err := os.CopyFS(filepath.Join(src, name), os.DirFS(filepath.Join("..", name))); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(src, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	source, err := os.ReadFile("../skeleton.go")
	if err != nil {
		t.Fatal(err)
	}
	write("skeleton.go", source)
	marker := "gozen-private-" + filepath.Base(filepath.Dir(dir))
	private := []string{"internal/config/_local.go", "internal/config/private.go", "internal/scaffold/templates/project/private.tmpl"}
	write(".gitignore", []byte(strings.Join(private, "\n")+"\n"))
	for _, name := range private {
		write(name, []byte("//go:build ignore\n\npackage config\n\nconst marker = \""+marker+"\"\n"))
	}
	cli := filepath.Join(dir, "gozen")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", cli, "./cmd/gozen")
	build.Dir = src
	build.Env = append(os.Environ(), "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("编译临时命令失败: %v\n%s", err, out)
	}
	binary, err := os.ReadFile(cli)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(binary, []byte(marker)) {
		t.Error("命令中包含了清单外的本地内容")
	}
	project := filepath.Join(dir, "project")
	if out, err := exec.CommandContext(t.Context(), cli, "init", "example.com/clean", "-d", project).CombinedOutput(); err != nil {
		t.Fatalf("创建项目失败: %v\n%s", err, out)
	}
	for _, name := range private {
		if _, err := os.Lstat(filepath.Join(project, name)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("生成目录不应含有 %s，检查结果 %v", name, err)
		}
	}
}

// 直接运行多个 CLI 进程，验证自动分配和显式争用都受同一项目锁保护。
func testConcurrentBFFs(t *testing.T, cli string) {
	dir := t.TempDir()
	if out, err := exec.CommandContext(t.Context(), cli, "init", "example.com/ports", "-d", dir).CombinedOutput(); err != nil {
		t.Fatalf("创建项目失败: %v\n%s", err, out)
	}
	names := []string{"admin", "order", "report", "console", "manage", "helpdesk", "fixed1", "fixed2"}
	var wg sync.WaitGroup
	start := make(chan struct{})
	outputs := make([][]byte, len(names))
	errs := make([]error, len(names))
	for i, name := range names {
		args := []string{"bff", name, "-d", dir}
		if strings.HasPrefix(name, "fixed") {
			args = append(args, "--port", "9182")
		}
		cmd := exec.CommandContext(t.Context(), cli, args...)
		wg.Go(func() {
			<-start
			outputs[i], errs[i] = cmd.CombinedOutput()
		})
	}
	close(start)
	wg.Wait()
	conflicts := 0
	for i, err := range errs {
		if err == nil {
			continue
		}
		if !strings.HasPrefix(names[i], "fixed") || !bytes.Contains(outputs[i], []byte("冲突")) {
			t.Fatalf("%s 生成失败: %v %s", names[i], err, outputs[i])
		}
		conflicts++
	}
	if conflicts != 1 {
		t.Fatalf("两个进程争用同一端口时应恰有一次冲突，得到 %d", conflicts)
	}
	paths, err := fs.Glob(os.DirFS(dir), "configs/*_bff/*.yaml")
	if err != nil || len(paths) != (2+len(names)-conflicts)*4 {
		t.Fatal("生成配置数量不符", paths, err)
	}
	used := map[string]string{}
	for _, name := range paths {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct{ Server struct{ Addr string } }
		if err := yaml.Unmarshal(data, &cfg); err != nil || cfg.Server.Addr == "" {
			t.Fatal(name, err)
		}
		if prev, exists := used[cfg.Server.Addr]; exists {
			t.Fatalf("%s 和 %s 重复使用 %s", prev, name, cfg.Server.Addr)
		}
		used[cfg.Server.Addr] = name
	}
	if used["127.0.0.1:9182"] == "" {
		t.Fatal("未使用指定端口")
	}
}

func testModelCommand(t *testing.T, project string) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, `go run ./tools/modelgen -database "default" -app "web_bff" -env "dev" -tables "" -config ""`},
		{[]string{"MODULE=user", "TABLES=users,user_roles"},
			`go run ./tools/modelgen -database "default" -app "web_bff" -env "dev" -tables "users,user_roles" -config "" -module "user"`},
		{[]string{"DATABASE=orders", "BFF=admin_bff", "CONFIG_ENV=test", "TABLES=orders,items", "CONFIG_FILE=configs/admin_bff/test.yaml"},
			`go run ./tools/modelgen -database "orders" -app "admin_bff" -env "test" -tables "orders,items" -config "configs/admin_bff/test.yaml"`},
	} {
		cmd := exec.CommandContext(t.Context(), "make", append([]string{"-n", "gen-model"}, tc.args...)...)
		cmd.Dir = project
		cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
		if out, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != tc.want {
			t.Fatalf("模型生成命令不符，期望 %s，得到 %s，错误 %v", tc.want, out, err)
		}
	}
}

// 在临时项目模拟业务显式注册，两个端共享一个中间件，只有管理端再挂载本端中间件。
func registerTestMiddleware(t *testing.T, project string) {
	t.Helper()
	replace := func(file, old, next string) {
		t.Helper()
		path := filepath.Join(project, "internal/bff", file)
		src, err := os.ReadFile(path)
		if err != nil || bytes.Count(src, []byte(old)) != 1 {
			t.Fatalf("无法定位 %s 的 %q: %v", file, old, err)
		}
		if err := os.WriteFile(path, bytes.Replace(src, []byte(old), []byte(next), 1), 0644); err != nil {
			t.Fatal(err)
		}
	}
	replace("middleware/audit.go", "c.Next()", "c.Header(\"X-Shared\", \"1\")\n\t\tc.Next()")
	replace("admin_bff/middleware/audit.go", "c.Next()", "c.Header(\"X-Local\", \"1\")\n\t\tc.Next()")
	for _, name := range []string{"web_bff", "admin_bff"} {
		file := name + "/router/router.go"
		imports := `shared "example.com/shop/v2/internal/bff/middleware"`
		handlers := "shared.Audit()"
		if name == "admin_bff" {
			imports = `local "example.com/shop/v2/internal/bff/admin_bff/middleware"` + "\n\t" + imports
			handlers += ", local.Audit()"
		}
		replace(file, "import (", "import (\n\t"+imports)
		replace(file, "api.Use(deps.API...)", "api.Use(deps.API...)\n\tapi.Use("+handlers+")")
	}
}
