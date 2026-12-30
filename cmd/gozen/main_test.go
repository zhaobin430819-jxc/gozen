package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestCommand(t *testing.T) {
	dir := t.TempDir()
	run := func(ok bool, args ...string) string {
		t.Helper()
		cmd := command()
		cmd.SetArgs(append([]string{"--dir", dir}, args...))
		var output bytes.Buffer
		cmd.SetOut(&output)
		cmd.SetErr(&output)
		if err := cmd.Execute(); (err == nil) != ok {
			t.Fatalf("命令 %v 执行结果不符，错误 %v，输出 %s", args, err, output.String())
		}
		return output.String()
	}
	if got := run(true, "version"); got != run(true, "--version") || !strings.Contains(got, "commit=") {
		t.Fatal(got)
	}
	run(false, "init")
	run(false, "init", "example.com/a", "extra")
	run(false, "init", "example.com/vendor/shop")
	run(false, "module", "order")
	run(true, "init", "example.com/shop")
	run(false, "init", "example.com/example")
	run(false, "module", "aux")
	run(false, "bff", "admin", "--module", "aux")
	run(false, "bff", "admin", "--module", "order")
	run(true, "module", "order")
	run(false, "bff", "admin", "--port", "0")
	run(false, "bff", "admin", "--port", "8180")
	got := run(true, "bff", "admin", "--module", "order", "--port", "9282")
	if !strings.Contains(got, "./cmd/admin_bff") || !strings.Contains(got, "127.0.0.1:9282/docs") {
		t.Fatal(got)
	}
	run(false, "bff", "admin_bff")
	run(false, "middleware", "audit")
	run(false, "middleware", "audit", "--shared", "--bff", "admin")
	run(false, "middleware", "audit", "--bff", "missing")
	run(false, "middleware", "audit", "--bff", "../web")
	run(false, "middleware", "doc", "--shared")
	run(false, "middleware", "../audit", "--shared")
	run(true, "middleware", "audit", "--shared")
	run(true, "middleware", "audit", "--bff", "admin")
	run(false, "middleware", "audit", "--bff", "admin_bff")
	run(false, "dev", "missing")
	run(false, "dev", "web", "app")
	run(false, "dev", "web", "--env", "../dev")
	run(false, "dev", "web", "--stop-timeout", "0")
	run(false, "dev", "web", "--debounce", "-1ms")
	run(false, "build", "gozen")
	run(false, "build", "web", "web_bff")
	run(false, "build", "--targets", "windows/amd64")
	run(false, "build", "--targets", "linux/amd64,linux/amd64")
	run(false, "build", "--targets", "")
	run(false, "build", "--out", ".")
	run(false, "build", "--version", "../release")
	run(false, "build", "--commit", "abc -X other.Name=foo")
	run(false, "build", "--built-at", "yesterday")
	run(false, "verify")
	run(false, "verify", ".")
}
