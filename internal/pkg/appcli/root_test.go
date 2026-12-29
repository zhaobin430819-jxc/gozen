package appcli_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	app "gozen.com/framework/cmd/app_bff/command"
	web "gozen.com/framework/cmd/web_bff/command"
)

func TestSeparateCommands(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("banner.txt", []byte("仅在启动时显示"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, newRoot := range map[string]func() *cobra.Command{"web_bff": web.New, "app_bff": app.New} {
		prefix := strings.ToUpper(name)
		t.Setenv(prefix+"_CONFIG", "")
		t.Setenv(prefix+"_ENV", "")
		t.Setenv(prefix+"_MYSQL_DSN", "")
		run := func(args ...string) string {
			t.Helper()
			root := newRoot()
			if root.Name() != name {
				t.Fatal(root.Name())
			}
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&out)
			root.SetArgs(args)
			if err := root.ExecuteContext(context.Background()); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out.String(), "仅在启动时显示") {
				t.Fatalf("%v 意外输出横幅", args)
			}
			return out.String()
		}
		for _, sub := range []string{"serve", "start", "stop", "restart", "status", "config validate", "version"} {
			cmd, _, err := newRoot().Find(strings.Fields(sub))
			if err != nil || cmd.CommandPath() != name+" "+sub {
				t.Fatal(sub, err)
			}
		}
		if !strings.Contains(run("version"), name) {
			t.Fatal("version needs config")
		}
		t.Setenv(prefix+"_MYSQL_DSN", "tcp(localhost:3306)/sample")
		dir := filepath.Join("configs", name)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		for _, env := range []string{"local", "test"} {
			path := filepath.Join(dir, env+".yaml")
			if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"config", "validate"}
			if env != "local" {
				args = append(args, "--env", env)
			}
			if !strings.Contains(run(args...), path) {
				t.Fatal(path)
			}
		}
		if !strings.Contains(run("stop"), "not running") {
			t.Fatal("not stopped")
		}
	}
}

func TestServeBanner(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("banner.txt", []byte("  {service}\n{env}"), 0600); err != nil {
		t.Fatal(err)
	}
	// 在初始化外部服务之前取消，验证启动入口输出，不占用监听端口。
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for name, newRoot := range map[string]func() *cobra.Command{"web_bff": web.New, "app_bff": app.New} {
		prefix := strings.ToUpper(name) + "_"
		for _, key := range []string{"BANNER_ENABLED", "RUNTIME_RUN_DIR", "RUNTIME_PID_FILE", "RUNTIME_LOG_FILE"} {
			t.Setenv(prefix+key, "")
		}
		for _, tc := range []struct{ enabled, pipe, want string }{
			{"true", "", "  " + name + "\ndev\n"},
			{"false", "", ""},
			{"true", "3", ""},
		} {
			t.Setenv("BFF_LISTEN_PIPE", tc.pipe)
			body := "banner: {enabled: " + tc.enabled + "}\nruntime: {runDir: run}\nmysql: {enabled: false}\nredis: {enabled: false}\n"
			if err := os.WriteFile("dev.yaml", []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := newRoot()
			var console bytes.Buffer
			cmd.SetErr(&console)
			cmd.SetArgs([]string{"serve", "--env", "dev", "--config", "dev.yaml"})
			if err := cmd.ExecuteContext(ctx); !errors.Is(err, context.Canceled) {
				t.Fatalf("%s 启动结果异常：%v", name, err)
			}
			if console.String() != tc.want {
				t.Fatalf("%s 开关为 %s、管道为 %q 时输出了 %q", name, tc.enabled, tc.pipe, console.String())
			}
		}
	}
}
