package appcli_test

import (
	"bytes"
	"context"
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
