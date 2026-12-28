package tooling

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"gozen.com/framework/internal/scaffold"
)

func TestSources(t *testing.T) {
	dir := t.TempDir()
	src := sources{dir, "web_bff", "config/dev.yaml"}
	write := func(name, content string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	snapshot := func() [32]byte {
		t.Helper()
		hash, err := src.snapshot()
		if err != nil {
			t.Fatal(err)
		}
		return hash
	}
	empty := snapshot()
	for _, name := range []string{"bin/web_bff", "run/test.pid", "cmd/app_bff/main.go", "internal/test_test.go",
		"internal/.draft.go", "internal/_temp/file.go", "internal/vendor/temp.go", "configs/web_bff/dev.yaml"} {
		write(name, "忽略")
	}
	if empty != snapshot() {
		t.Fatal("无关文件触发了重载")
	}
	for _, name := range []string{"cmd/web_bff/main.go", "internal/bff/web_bff/service/test.go", "internal/module/data.go",
		"go.mod", "go.sum", "config/dev.yaml", "configs/shared/defaults.yml"} {
		path := write(name, "a")
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		before := snapshot()
		write(name, "b")
		if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		after := snapshot()
		if before == empty || after == before || after == empty {
			t.Fatalf("未识别新增或同时间戳写入: %s", name)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if snapshot() != empty {
			t.Fatalf("未识别删除: %s", name)
		}
	}
}

func TestProjectSelection(t *testing.T) {
	dir := t.TempDir()
	if err := scaffold.Init(dir, "example.com/demo/v2"); err != nil {
		t.Fatal(err)
	}
	module, commands, err := project(dir, nil)
	if err != nil || module != "example.com/demo/v2" || !slices.Equal(commands, []string{"app_bff", "web_bff", "worker"}) {
		t.Fatalf("模块或命令不符: %s %v %v", module, commands, err)
	}
	_, commands, err = project(dir, []string{"web"})
	if err != nil || !slices.Equal(commands, []string{"web_bff"}) {
		t.Fatal(commands, err)
	}
	_, commands, err = project(dir, []string{"worker"})
	if err != nil || !slices.Equal(commands, []string{"worker"}) {
		t.Fatal(commands, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	opts := BuildOptions{Version: "dev", Commit: "abc", Targets: Targets()}
	if err := Build(ctx, dir, nil, opts, io.Discard, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatalf("未中止已取消的构建: %v", err)
	}
	files, err := os.ReadDir(filepath.Join(dir, "bin/dist"))
	if err != nil || len(files) != 0 {
		t.Fatalf("残留临时目录: %v %v", files, err)
	}
}

func TestStopTimeout(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "server")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntrap '' TERM\n: > ready\nexec sleep 60\n"), 0755); err != nil {
		t.Fatal(err)
	}
	var child service
	var output bytes.Buffer
	if err := child.start(dir, script, nil, 50*time.Millisecond, io.Discard, &output); err != nil {
		t.Fatal(err)
	}
	defer child.stop(io.Discard)
	pid := child.pid
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("模拟进程未启动")
		}
		time.Sleep(10 * time.Millisecond)
	}
	child.stop(&output)
	if !strings.Contains(output.String(), "强制结束") || !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) || child.done != nil {
		t.Fatalf("未回收超时进程: %d %s", pid, output.String())
	}
}

func TestInvalidArtifacts(t *testing.T) {
	for _, name := range []string{"", "extra", "linux-amd64/app_bff", "windows-amd64/web_bff", "linux-arm64/unexpected"} {
		dir := t.TempDir()
		if name != "" {
			path := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("non-binary"), 0644); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := checksums(dir); err == nil {
			t.Fatalf("接受了非法产物 %q", name)
		}
	}
}

// 用一个可暂停的编译器确保保存发生在编译过程中，避免依赖真实编译速度。
func TestSaveDuringBuild(t *testing.T) {
	dir := t.TempDir()
	if err := scaffold.Init(dir, "example.com/demo"); err != nil {
		t.Fatal(err)
	}
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0755); err != nil {
			t.Fatal(err)
		}
	}
	write("go", `#!/bin/sh
set -eu
while [ "$1" != -o ]; do shift; done
cp server "$2"
echo build >> builds
while [ ! -f resume ]; do sleep 0.02; done
`)
	write("server", `#!/bin/sh
set -eu
if [ "$1" = config ]; then exit 0; fi
echo serve >> starts
exec sleep 60
`)
	t.Setenv("WEB_BFF_CONFIG", "")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- Dev(ctx, dir, "web", DevOptions{Env: "dev", Debounce: 100 * time.Millisecond, StopTimeout: time.Second}, io.Discard, io.Discard)
	}()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("监听未停止")
		}
	}()
	wait := func(name string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if data, err := os.ReadFile(filepath.Join(dir, name)); err == nil && len(data) > 0 {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("未等到 %s", name)
	}
	wait("builds")
	for _, value := range []string{"a", "b", "c"} {
		write("cmd/web_bff/new.go", "package main\nvar _ = "+value+"\n")
	}
	write("resume", "")
	wait("starts")
	for name, want := range map[string]string{"builds": "build\nbuild\n", "starts": "serve\n"} {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(data) != want {
			t.Errorf("%s 记录与预期不符 %q %v", name, data, err)
		}
	}
}

func TestSourceLinks(t *testing.T) {
	dir := t.TempDir()
	src := sources{dir, "web_bff", "configs/web_bff/dev.yaml"}
	if err := os.Mkdir(filepath.Join(dir, "internal"), 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "internal", "shared.go")
	replace := func(target string) {
		t.Helper()
		if err := os.Symlink(target, link+".tmp"); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(link+".tmp", link); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func() [32]byte {
		t.Helper()
		hash, err := src.snapshot()
		if err != nil {
			t.Fatal(err)
		}
		return hash
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("first", "a")
	write("second", "b")
	replace("../first")
	initial := snapshot()
	write("first", "b")
	changed := snapshot()
	replace("../second")
	switched := snapshot()
	if initial == changed || changed == switched {
		t.Fatal("未识别链接目标内容变化或相同内容的链接改指")
	}
	if err := os.Remove(filepath.Join(dir, "second")); err != nil {
		t.Fatal(err)
	}
	if snapshot() == switched {
		t.Fatal("未识别失效链接")
	}
	write("second", "b")
	if snapshot() != switched {
		t.Fatal("未识别链接恢复")
	}
	replace("shared.go")
	_ = snapshot()
	replace("..")
	before := snapshot()
	write("first", "c")
	if snapshot() != before {
		t.Fatal("目录链接不应递归扫描")
	}
}

func TestServiceGroup(t *testing.T) {
	for _, mode := range []string{"正常停止", "主进程提前退出", "派生进程忽略终止信号"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			script := filepath.Join(dir, "serve")
			data := `#!/bin/sh
set -eu
if [ "$2" = "派生进程忽略终止信号" ]; then
  sh -c 'trap "" TERM; echo $$ > worker; exec sleep 60' >/dev/null 2>&1 &
else
  sleep 60 >/dev/null 2>&1 &
  echo $! > worker
fi
if [ "$2" = "主进程提前退出" ]; then exit 7; fi
exec sleep 60
`
			if err := os.WriteFile(script, []byte(data), 0755); err != nil {
				t.Fatal(err)
			}
			var child service
			if err := child.start(dir, script, []string{mode}, 250*time.Millisecond, io.Discard, io.Discard); err != nil {
				t.Fatal(err)
			}
			defer child.stop(io.Discard)
			group := child.pid
			var worker int
			deadline := time.Now().Add(5 * time.Second)
			for worker <= 1 {
				data, _ := os.ReadFile(filepath.Join(dir, "worker"))
				worker, _ = strconv.Atoi(strings.TrimSpace(string(data)))
				if time.Now().After(deadline) {
					t.Fatal("未启动派生进程")
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Cleanup(func() {
				if pgid, err := syscall.Getpgid(worker); err == nil && pgid == group {
					_ = syscall.Kill(worker, syscall.SIGKILL)
				}
			})
			if mode == "主进程提前退出" {
				select {
				case err := <-child.done:
					child = service{}
					if err == nil || !strings.Contains(err.Error(), "exit status 7") {
						t.Fatalf("未保留提前退出错误: %v", err)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("主进程提前退出后未清理进程组")
				}
			} else {
				var output bytes.Buffer
				child.stop(&output)
				if strings.Contains(output.String(), "强制结束") != (mode == "派生进程忽略终止信号") {
					t.Fatalf("服务停止方式异常: %s", output.String())
				}
			}
			for !errors.Is(syscall.Kill(-group, 0), syscall.ESRCH) {
				if time.Now().After(deadline) {
					t.Fatalf("遗留进程组 %d，派生进程 %d", group, worker)
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
	}
}
