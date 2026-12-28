//go:build tooling

package integration

import (
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// 保留本机工具链和模块缓存设置，隔离宿主机各端的配置、运行目录及启动管道。
func toolEnvironment(cmd *exec.Cmd, overrides ...string) []string {
	env := slices.DeleteFunc(cmd.Environ(), func(entry string) bool {
		key, _, _ := strings.Cut(entry, "=")
		return strings.Contains(key, "_BFF_") || key == "BFF_LISTEN_PIPE"
	})
	return append(append(env, "GOWORK=off"), overrides...)
}

func toolCommand(t *testing.T, dir string, success bool, program string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), program, args...)
	cmd.Dir = dir
	cmd.Env = toolEnvironment(cmd)
	out, err := cmd.CombinedOutput()
	if (err == nil) != success {
		t.Fatalf("%s %v 执行结果不符: %v\n%s", program, args, err, out)
	}
	return string(out)
}

func TestProjectTools(t *testing.T) {
	dir := t.TempDir()
	cli, project := filepath.Join(dir, "gozen"), filepath.Join(dir, "shop")
	toolCommand(t, "..", true, "go", "build", "-trimpath", "-o", cli, "./cmd/gozen")
	toolCommand(t, dir, true, cli, "init", "example.com/shop/v2", "--dir", project)
	toolCommand(t, dir, true, cli, "bff", "admin", "-d", project)
	t.Run("热重载", func(t *testing.T) {
		t.Run("终端挂断", func(t *testing.T) { testDev(t, cli, project, syscall.SIGHUP) })
		t.Run("中断", func(t *testing.T) { testDev(t, cli, project, os.Interrupt) })
	})
	t.Run("构建和校验", func(t *testing.T) { testDist(t, cli, project) })
}

func readToolFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeToolFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
}

func testDev(t *testing.T, cli, project string, shutdown os.Signal) {
	// 模拟宿主机已有的端级变量，测试不得改写项目外的 PID 文件或连接真实依赖。
	externalPID := filepath.Join(t.TempDir(), "host.pid")
	writeToolFile(t, externalPID, []byte("保留"))
	t.Setenv("ADMIN_BFF_RUNTIME_PID_FILE", externalPID)
	t.Setenv("ADMIN_BFF_MYSQL_ENABLED", "true")
	t.Setenv("ADMIN_BFF_CONFIG", "host.yaml")
	t.Setenv("BFF_LISTEN_PIPE", "3")
	source := filepath.Join(project, "internal/bff/admin_bff/service/hello.go")
	original := readToolFile(t, source)
	target := filepath.Join(t.TempDir(), "hello.go")
	if err := os.Rename(source, target); err != nil {
		t.Fatal(err)
	}
	defer func() {
		writeToolFile(t, target, original)
		if err := os.Rename(target, source); err != nil {
			t.Error(err)
		}
	}()
	if err := os.Symlink(target, source); err != nil {
		t.Fatal(err)
	}
	// 让每代 BFF 启动一个同组的辅助进程，验证重载和退出时均能回收。
	helper := filepath.Join(project, "cmd/admin_bff/worker.go")
	writeToolFile(t, helper, []byte(`package main

import (
	"os"
	"os/exec"
)

func init() {
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		if err := exec.Command("sleep", "180").Start(); err != nil {
			panic(err)
		}
	}
}
`))
	defer os.Remove(helper)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	log, err := os.CreateTemp(t.TempDir(), "dev-*.log")
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	cmd := exec.Command(cli, "dev", "admin", "--dir", project, "--debounce", "100ms", "--stop-timeout", "3s")
	cmd.Stdout, cmd.Stderr = log, log
	runDir := filepath.Join(project, "run/admin_bff/dev")
	cmd.Env = toolEnvironment(cmd, "GIN_MODE=release", "ADMIN_BFF_SERVER_ADDR="+addr,
		"ADMIN_BFF_RUNTIME_RUN_DIR="+runDir, "TMPDIR="+tmp)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func(result chan error) {
		result <- cmd.Wait()
		close(result)
	}(done)
	stop := func() {
		t.Helper()
		_ = cmd.Process.Signal(shutdown)
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("监听进程退出失败: %v", err)
			}
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			<-done
			t.Error("监听进程未按时停止")
		}
	}
	defer func() {
		if done != nil {
			stop()
		}
		if t.Failed() {
			t.Log(string(readToolFile(t, log.Name())))
		}
	}()
	wait := func(desc string, ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(90 * time.Second)
		for !ready() {
			select {
			case err := <-done:
				t.Fatalf("等待%s时监听进程提前退出: %v", desc, err)
			case <-time.After(100 * time.Millisecond):
				if time.Now().After(deadline) {
					t.Fatalf("等待%s超时", desc)
				}
			}
		}
	}
	pidFile := filepath.Join(runDir, "admin_bff.pid")
	pid := func() int {
		data, _ := os.ReadFile(pidFile)
		n, _ := strconv.Atoi(strings.TrimSpace(string(data)))
		return n
	}
	client := http.Client{Timeout: time.Second}
	defer client.CloseIdleConnections()
	serves := func(message string) bool {
		resp, err := client.Get("http://" + addr + "/api/admin/v1/hello?name=Ada&lang=en")
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		return err == nil && resp.StatusCode == 200 && bytes.Contains(body, []byte(`"message":"`+message+`"`))
	}
	const greeting = "Hello, Ada!"
	wait("首次启动", func() bool { return pid() > 0 && serves(greeting) })
	old := pid()
	writeToolFile(t, target, append(bytes.Clone(original), []byte("\nvar _ = missingSymbol\n")...))
	wait("编译错误", func() bool { return bytes.Contains(readToolFile(t, log.Name()), []byte("编译失败")) })
	if pid() != old || !serves(greeting) {
		t.Fatal("编译失败时原服务不可用")
	}
	config := filepath.Join(project, "configs/admin_bff/dev.yaml")
	yaml := readToolFile(t, config)
	defer writeToolFile(t, config, yaml)
	writeToolFile(t, config, []byte("server: ["))
	writeToolFile(t, target, bytes.Replace(original, []byte("Message: result.Message"), []byte(`Message: "v2 " + result.Message`), 1))
	wait("配置错误", func() bool { return bytes.Contains(readToolFile(t, log.Name()), []byte("配置校验失败")) })
	if pid() != old || !serves(greeting) {
		t.Fatal("配置校验失败时原服务不可用")
	}
	writeToolFile(t, config, yaml)
	wait("热重载", func() bool { return pid() > 0 && pid() != old && serves("v2 "+greeting) })
	if !errors.Is(syscall.Kill(-old, 0), syscall.ESRCH) {
		t.Fatalf("旧进程组仍存在: %d", old)
	}
	last := pid()
	stop()
	done = nil
	if _, err := os.Stat(pidFile); !errors.Is(err, os.ErrNotExist) || !errors.Is(syscall.Kill(-last, 0), syscall.ESRCH) {
		t.Fatalf("退出后仍有 PID 文件或服务进程组: %d", last)
	}
	if string(readToolFile(t, externalPID)) != "保留" {
		t.Fatal("测试修改了外部 PID 文件")
	}
	if paths, err := filepath.Glob(filepath.Join(tmp, "gozen-dev-*")); err != nil || len(paths) != 0 {
		t.Fatalf("临时目录未清理: %v %v", paths, err)
	}
	if l, err := net.Listen("tcp", addr); err != nil {
		t.Fatalf("端口未释放: %v", err)
	} else {
		l.Close()
	}
}

func testDist(t *testing.T, cli, project string) {
	target := runtime.GOOS + "/" + runtime.GOARCH
	output := filepath.Join(project, "bin/dist/test")
	platform := filepath.Join(output, runtime.GOOS+"-"+runtime.GOARCH)
	toolCommand(t, project, true, "make", "-j2", "dist", "verify-dist", "GOZEN="+cli, "VERSION=v1.2.3", "COMMIT=abc123", "BUILT_AT=2026-01-02T03:04:05Z", "TARGETS="+target, "DIST_DIR="+output)
	toolCommand(t, project, true, "make", "verify-dist", "GOZEN="+cli, "DIST_DIR="+output)
	for _, name := range []string{"admin_bff", "web_bff", "app_bff", "worker"} {
		out := toolCommand(t, project, true, filepath.Join(platform, name), "version")
		if !strings.HasPrefix(out, name+" v1.2.3 commit=abc123 built=2026-01-02T03:04:05Z ") {
			t.Fatal(out)
		}
	}
	verify := func(success bool) {
		t.Helper()
		toolCommand(t, t.TempDir(), success, cli, "verify", output)
	}
	toolCommand(t, project, false, cli, "build", "admin", "--targets", target, "--out", output)
	verify(true)
	manifest := filepath.Join(output, "SHA256SUMS")
	sums := readToolFile(t, manifest)
	// 即使清单和目录被同时改名，也必须从程序内部识别平台错配。
	other := "linux-amd64"
	if runtime.GOOS == "linux" {
		other = "darwin-amd64"
	}
	wrong := filepath.Join(output, other)
	if err := os.Rename(platform, wrong); err != nil {
		t.Fatal(err)
	}
	writeToolFile(t, manifest, bytes.ReplaceAll(sums, []byte(filepath.Base(platform)), []byte(other)))
	verify(false)
	if err := os.Rename(wrong, platform); err != nil {
		t.Fatal(err)
	}
	writeToolFile(t, manifest, bytes.Replace(sums, []byte("admin_bff"), []byte("../../outside"), 1))
	verify(false)
	writeToolFile(t, manifest, sums)
	binary := filepath.Join(platform, "admin_bff")
	if err := os.Chmod(binary, 0644); err != nil {
		t.Fatal(err)
	}
	if out := toolCommand(t, project, false, cli, "verify", output); !strings.Contains(out, "执行权限") {
		t.Fatalf("未准确报告权限错误: %s", out)
	}
	if err := os.Chmod(binary, 0755); err != nil {
		t.Fatal(err)
	}
	verify(true)
	f, err := os.OpenFile(binary, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("tampered"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	verify(false)
	if err := os.Remove(binary); err != nil {
		t.Fatal(err)
	}
	verify(false)
	if err := os.Symlink("app_bff", binary); err != nil {
		t.Fatal(err)
	}
	verify(false)
	writeToolFile(t, filepath.Join(project, "cmd/admin_bff/broken.go"), []byte("package main\nvar _ = missingSymbol\n"))
	toolCommand(t, project, false, cli, "build", "admin", "--targets", target, "--out", "bin/dist/failed")
	entries, err := os.ReadDir(filepath.Dir(output))
	if err != nil || len(entries) != 1 || entries[0].Name() != "test" {
		t.Fatalf("失败时留下了产物: %v %v", entries, err)
	}
}
