package scaffold

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/mod/modfile"
	"gozen.com/framework/internal/config"
)

const sample = "example.com/retail/store/v2"

func initProject(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "项目 1")
	if err := Init(root, sample); err != nil {
		t.Fatal(err)
	}
	return root
}

func read(t *testing.T, dir, file string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func missing(t *testing.T, dir, file string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(dir, file)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("%s 不应存在，得到 %v", file, err)
	}
}

func TestInitStandalone(t *testing.T) {
	dir := initProject(t)
	if !strings.Contains(read(t, dir, "banner.txt"), "GoZen") {
		t.Fatal("新项目根目录缺少 GoZen 横幅")
	}
	if got := modfile.ModulePath([]byte(read(t, dir, "go.mod"))); got != sample {
		t.Fatal(got)
	}
	for _, path := range []string{"cmd/gozen", ".git", ".openidea", ".env", "run", "bin", "configs/web_bff/local.yaml", "internal/scaffold", "skeleton.go"} {
		missing(t, dir, path)
	}
	if !strings.Contains(read(t, dir, "Makefile"), sample+"/internal/pkg/buildinfo") {
		t.Fatal("构建命令未更新模块路径")
	}
	if err := fs.WalkDir(os.DirFS(dir), ".", func(name string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.Contains(read(t, dir, name), sourceModule) {
			t.Errorf("%s 保留了框架模块路径", name)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := Init(dir, "example.org/other"); err == nil {
		t.Fatal("重复初始化未被拒绝")
	}
	if got := modfile.ModulePath([]byte(read(t, dir, "go.mod"))); got != sample {
		t.Fatal("原项目模块名被覆盖", got)
	}
}

func TestGenerateModulesAndBFFs(t *testing.T) {
	dir := initProject(t)
	// 模拟开发机的端口覆盖，生成器不应把它写入任何配置。
	t.Setenv("ADMIN_BFF_SERVER_ADDR", "127.0.0.1:19090")
	if err := Module(dir, "order"); err != nil {
		t.Fatal(err)
	}
	if err := Module(dir, "order"); err == nil {
		t.Fatal("不应覆盖已有模块")
	}
	for _, tc := range []struct {
		input, business, name string
		port, want            int
	}{
		{"admin", "order", "admin_bff", 0, 8182},
		{"ops_bff", "hello", "ops_bff", 0, 8183},
		{"team2", "order", "team2_bff", 9180, 9180},
	} {
		name, dev, err := BFF(dir, tc.input, tc.business, tc.port)
		if err != nil || name != tc.name || dev != tc.want {
			t.Fatalf("生成 %s 得到 %s %d %v", tc.name, name, dev, err)
		}
		// 只检查模板自身的值。运行时环境变量覆盖由配置包单独验证。
		for _, pair := range os.Environ() {
			key, _, _ := strings.Cut(pair, "=")
			if strings.HasPrefix(key, strings.ToUpper(name)+"_") {
				t.Setenv(key, "")
			}
		}
		for _, env := range environments {
			file := env.name
			if file == "local" {
				file = "local.example"
			}
			cfg, err := config.Load(name, config.Options{File: filepath.Join(dir, "configs", name, file+".yaml")})
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Server.Addr != fmt.Sprintf("127.0.0.1:%d", dev+env.offset) || cfg.Server.Prefix != "/api/"+strings.TrimSuffix(name, "_bff")+"/v1" {
				t.Fatal(cfg.Server, err)
			}
			if cfg.Banner.Enabled != (env.name == "dev" || env.name == "local") {
				t.Fatalf("%s 的 %s 横幅开关错误", name, env.name)
			}
			if cfg.Env != env.name || cfg.MySQL.Enabled || cfg.Redis.Enabled || cfg.Docs.Enabled != (env.name == "dev") || cfg.Runtime.RunDir != filepath.Join(dir, "run", name, env.name) {
				t.Fatalf("%s/%s 的环境、依赖、文档或运行目录不正确", name, env.name)
			}
		}
	}
	if _, _, err := BFF(dir, "admin_bff", "hello", 0); err == nil {
		t.Fatal("不应覆盖已有端")
	}
	if !strings.Contains(read(t, dir, "internal/bff/admin_bff/router/router.go"), "RegisterOrder") {
		t.Fatal("原有路由被覆盖")
	}
	if !strings.Contains(read(t, dir, "internal/bff/web_bff/router/router.go"), "RegisterHello") {
		t.Fatal("不应修改既有端")
	}
}

func TestInvalidInputs(t *testing.T) {
	tmp := t.TempDir()
	for _, name := range []string{"", "../bad", "https://example.com/a", "example.com/a b", "example.com/x\nreplace a => b", "example.com/x/v1", "example.com/vendor/shop", "example.com/shop/vendor"} {
		if err := Init(filepath.Join(tmp, "bad"), name); err == nil {
			t.Fatalf("接受无效路径 %q", name)
		}
	}
	missing(t, tmp, "bad")
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module example.com/other\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Module(tmp, "order"); err == nil {
		t.Fatal("不应修改非 GoZen 项目")
	}
	dir := initProject(t)
	for _, name := range []string{"", "../bad", "x/y", "main", "init", "type", "vendor", "internal", "testdata", "Order", "1st", "a-b", "aux", "con", "nul", "prn", "com1", "lpt9"} {
		if err := Module(dir, name); err == nil {
			t.Fatalf("接受无效模块名 %q", name)
		}
	}
	missing(t, dir, "internal/module/aux")
	for _, name := range []string{"../bad", "a/b", "_bff", "Admin", "a b", "0a", "foo_bff_bff"} {
		if _, _, err := BFF(dir, name, "hello", 0); err == nil {
			t.Fatalf("接受无效端名 %q", name)
		}
	}
	for _, port := range []int{8180, 8281, 7980, -1, 100, 65336} {
		if _, _, err := BFF(dir, "admin", "hello", port); err == nil {
			t.Fatalf("接受冲突或越界的端口 %d", port)
		}
	}
	if _, _, err := BFF(dir, "admin", "missing", 0); err == nil {
		t.Fatal("接受未生成的模块")
	}
	for _, path := range []string{"cmd/admin_bff", "internal/app/admin_bff.go", "configs/admin_bff", "internal/bff/admin_bff"} {
		missing(t, dir, path)
	}
}

func TestProjectPathSegments(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, "example.com/vendor-tools/shop/v2"); err != nil {
		t.Fatal(err)
	}
	if err := Module(dir, "auxiliary"); err != nil {
		t.Fatal(err)
	}
	// 已有项目可能手动修改过模块路径，增量生成也要在落盘前拒绝。
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/vendor/shop\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Module(dir, "order"); err == nil {
		t.Fatal("不应在非法模块路径下生成业务代码")
	}
	if _, _, err := BFF(dir, "admin", "hello", 0); err == nil {
		t.Fatal("不应在非法模块路径下生成新端")
	}
	missing(t, dir, "internal/module/order")
	missing(t, dir, "cmd/admin_bff")
}

func TestWriteRollback(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	original := []byte("手工文件")
	if err := root.WriteFile("existing", original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := (files{"a/b/file": original, "existing": nil}).write(root); err == nil {
		t.Fatal("写入冲突未报告")
	}
	missing(t, dir, "a")
	if got, err := root.ReadFile("existing"); err != nil || !bytes.Equal(got, original) {
		t.Fatal("手工文件已更改", err)
	}
	outside := t.TempDir()
	if err := root.Symlink(outside, "link"); err != nil {
		t.Fatal(err)
	}
	if err := (files{"link/out": original}).write(root); err == nil {
		t.Fatal("不应沿符号链接写入")
	}
	missing(t, outside, "out")
}

func TestMiddleware(t *testing.T) {
	dir := initProject(t)
	for _, base := range []string{sharedMiddleware, "internal/bff/web_bff/middleware", "internal/bff/app_bff/middleware"} {
		if !strings.Contains(read(t, dir, base+"/doc.go"), "package middleware") {
			t.Fatal("缺少中间件包说明", base)
		}
		// 还原没有中间件目录的旧项目。
		if err := os.RemoveAll(filepath.Join(dir, base)); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := BFF(dir, "ops", "hello", 0); err != nil {
		t.Fatal(err)
	}
	read(t, dir, "internal/bff/ops_bff/middleware/doc.go")
	doc := filepath.Join(dir, sharedMiddleware, "doc.go")
	read(t, dir, sharedMiddleware+"/doc.go")
	const custom = "// middleware 自定义说明。\npackage middleware\n"
	if err := os.WriteFile(doc, []byte(custom), 0644); err != nil {
		t.Fatal(err)
	}
	for _, bff := range []string{"", "web_bff", "app"} {
		file, err := Middleware(dir, "audit", bff == "", bff)
		if err != nil || !strings.Contains(read(t, dir, file), "func Audit() gin.HandlerFunc") {
			t.Fatal(file, err)
		}
		if err := os.WriteFile(filepath.Join(dir, file), []byte(custom), 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := Middleware(dir, "audit", bff == "", bff); !errors.Is(err, fs.ErrExist) || read(t, dir, file) != custom {
			t.Fatal("未保护已有中间件", file, err)
		}
	}
	if err := Module(dir, "order"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := BFF(dir, "admin", "order", 0); err != nil {
		t.Fatal(err)
	}
	read(t, dir, "internal/bff/admin_bff/middleware/doc.go")
	if read(t, dir, sharedMiddleware+"/doc.go") != custom || read(t, dir, sharedMiddleware+"/audit.go") != custom {
		t.Fatal("新增端修改了公用代码")
	}
	missing(t, dir, "internal/bff/admin_bff/middleware/audit.go")
}
