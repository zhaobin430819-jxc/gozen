// tooling 包实现面向当前 GoZen 项目的开发和构建命令。
package tooling

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"gozen.com/framework/internal/pkg/bffname"
	"gozen.com/framework/internal/scaffold"
)

func resolve(dir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}

func appName(name string) string {
	return strings.TrimSuffix(name, "_bff") + "_bff"
}

func commandName(name string) bool { return name == "gozen" || name == "worker" || bffname.Valid(name) }

// 仅从项目中已存在的命令入口选择构建目标。生成项目通常没有 cmd/gozen。
func project(dir string, requested []string) (string, []string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", nil, err
	}
	defer root.Close()
	module, err := scaffold.ProjectPath(root)
	if err != nil {
		return "", nil, err
	}
	entries, err := os.ReadDir(filepath.Join(dir, "cmd"))
	if err != nil {
		return "", nil, err
	}
	var commands []string
	for _, entry := range entries {
		if entry.IsDir() && commandName(entry.Name()) {
			commands = append(commands, entry.Name())
		}
	}
	if len(commands) == 0 {
		return "", nil, fmt.Errorf("cmd 下未找到 BFF、worker 或 gozen 命令")
	}
	if len(requested) == 0 {
		return module, commands, nil
	}
	var selected []string
	for _, name := range requested {
		if name != "gozen" && (name != "worker" || !slices.Contains(commands, name)) {
			name = appName(name)
		}
		if !slices.Contains(commands, name) || slices.Contains(selected, name) {
			return "", nil, fmt.Errorf("命令不存在或重复: %s", name)
		}
		selected = append(selected, name)
	}
	slices.Sort(selected)
	return module, selected, nil
}

// 编译器和校验命令使用独立进程组，取消时一并终止子任务。
func run(ctx context.Context, dir string, stdout, stderr io.Writer, env []string, program string, args ...string) error {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, stdout, stderr
	cmd.Env = append(cmd.Environ(), env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	return cmd.Run()
}
