//go:build modelgen

package integration

import (
	"bytes"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/go-sql-driver/mysql"
	"gozen.com/framework"
	"gozen.com/framework/internal/scaffold"
)

// 仅在独立测试库创建新表。只清理由本次测试成功创建的表。
func TestModelGeneration(t *testing.T) {
	dsn := os.Getenv("INTEGRATION_MYSQL_DSN")
	if dsn == "" {
		t.Fatal("请设置独立测试库 INTEGRATION_MYSQL_DSN")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, tc := range []struct{ table, schema string }{
		{"users", "id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY, name VARCHAR(40) NOT NULL"},
		{"user_roles", "user_id BIGINT UNSIGNED NOT NULL, role_id INT NOT NULL, label VARCHAR(40) NOT NULL, PRIMARY KEY (user_id, role_id)"},
		{"events", "id INT NOT NULL UNIQUE, message VARCHAR(40) NOT NULL"},
	} {
		if _, err := db.ExecContext(t.Context(), "CREATE TABLE "+tc.table+" ("+tc.schema+") ENGINE=InnoDB"); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := db.Exec("DROP TABLE " + tc.table); err != nil {
				t.Error(err)
			}
		}()
	}

	for _, path := range []string{"gozen.com/framework", "example.com/shop/v2"} {
		t.Run(path, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name string, data []byte) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			read := func(name string) []byte {
				t.Helper()
				data, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			if path == "gozen.com/framework" {
				if err := os.CopyFS(dir, gozen.Skeleton); err != nil {
					t.Fatal(err)
				}
				makefile, err := os.ReadFile("../Makefile")
				if err != nil {
					t.Fatal(err)
				}
				write("Makefile", makefile)
			} else if err := scaffold.Init(dir, path); err != nil {
				t.Fatal(err)
			}
			if err := scaffold.Module(dir, "user"); err != nil {
				t.Fatal(err)
			}
			run := func(program string, args ...string) {
				t.Helper()
				cmd := exec.CommandContext(t.Context(), program, args...)
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "GOWORK=off", "APP_BFF_MYSQL_ORDERS_DSN="+dsn)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%s %v 失败: %v\n%s", program, args, err, out)
				}
			}
			write("test.yaml", []byte("mysql: {orders: {enabled: true}}\nredis: {enabled: false}\n"))
			args := []string{"gen-model", "CONFIG_FILE=test.yaml", "CONFIG_ENV=test", "BFF=app_bff", "DATABASE=orders", "TABLES=users,user_roles,events"}
			run("make", append(args, "MODULE=")...)
			if _, err := os.Stat(filepath.Join(dir, "internal/generated/orders/repository")); !os.IsNotExist(err) {
				t.Fatal("旧命令不应生成仓储", err)
			}
			const base = "internal/module/user/"
			manual := read(base + "repository/memory.go")
			for range 2 {
				run("make", append(args, "MODULE=user")...)
			}
			if !bytes.Equal(manual, read(base+"repository/memory.go")) {
				t.Fatal("手写仓储被覆盖")
			}
			for _, table := range []string{"users", "user_roles", "events"} {
				for _, layer := range []string{"model", "query", "repository"} {
					src := read(base + layer + "/" + table + ".gen.go")
					if layer != "model" && !bytes.Contains(src, []byte(path+"/"+base+"model")) {
						t.Fatal("模型导入路径不正确", table, layer)
					}
				}
			}
			events := string(read(base + "repository/events.gen.go"))
			if strings.Contains(events, "ByKey") || strings.Contains(events, ".Delete(") || strings.Contains(events, ".Updates(") {
				t.Fatal("无主键表不能生成按键读写方法")
			}
			src, err := os.ReadFile("testdata/modelgen/repository_test.go.tmpl")
			if err != nil {
				t.Fatal(err)
			}
			write(base+"repository/mysql_test.go", bytes.ReplaceAll(src, []byte("{{.Path}}"), []byte(path)))
			run("go", "test", "-count=1", "./internal/generated/orders/...", "./internal/module/user/...")
		})
	}
}
