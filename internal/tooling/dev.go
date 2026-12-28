package tooling

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

type DevOptions struct {
	Env, Config           string
	Debounce, StopTimeout time.Duration
}

func (s sources) prepare(ctx context.Context, binary string, args []string, stdout, stderr io.Writer) error {
	fmt.Fprintf(stdout, "正在编译 %s\n", s.name)
	env := []string{"GOWORK=off", "GOOS=" + runtime.GOOS, "GOARCH=" + runtime.GOARCH}
	if err := run(ctx, s.dir, stdout, stderr, env, "go", "build", "-trimpath", "-buildvcs=false", "-o", binary, "./cmd/"+s.name); err != nil {
		return fmt.Errorf("编译失败: %w", err)
	}
	if err := run(ctx, s.dir, stdout, stderr, nil, binary, append([]string{"config", "validate"}, args...)...); err != nil {
		return fmt.Errorf("配置校验失败: %w", err)
	}
	return nil
}

// Dev 在旧服务仍可用时构建和校验候选程序，只有成功后才切换。
func Dev(ctx context.Context, dir, name string, opts DevOptions, stdout, stderr io.Writer) error {
	if valid, _ := regexp.MatchString("^[a-zA-Z0-9_-]+$", opts.Env); !valid {
		return fmt.Errorf("无效的环境名: %q", opts.Env)
	}
	if opts.Debounce < 0 || opts.StopTimeout <= 0 {
		return fmt.Errorf("--debounce 不能为负，--stop-timeout 必须为正")
	}
	name = appName(name)
	if _, _, err := project(dir, []string{name}); err != nil {
		return err
	}
	if opts.Config == "" {
		opts.Config = os.Getenv(strings.ToUpper(name) + "_CONFIG")
	}
	if opts.Config == "" {
		opts.Config = filepath.Join("configs", name, opts.Env+".yaml")
	}
	src := sources{dir, name, opts.Config}
	args := []string{"--env", opts.Env, "--config", opts.Config}
	tmp, err := os.MkdirTemp("", "gozen-dev-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	tmp, err = filepath.Abs(tmp)
	if err != nil {
		return err
	}
	var current service
	defer current.stop(stderr)
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	fmt.Fprintf(stdout, "监听 %s，环境 %s，配置 %s\n", name, opts.Env, opts.Config)
	last, err := src.snapshot()
	if err != nil {
		return err
	}
	var deadline time.Time
	pending := true
	slot := 0
	for ctx.Err() == nil {
		if pending && !time.Now().Before(deadline) {
			pending = false
			binary := filepath.Join(tmp, fmt.Sprintf("server-%d", slot))
			err := src.prepare(ctx, binary, args, stdout, stderr)
			if ctx.Err() != nil {
				return nil
			}
			if err != nil {
				fmt.Fprintf(stderr, "%v，等待文件变化\n", err)
				continue
			}
			// 编译期间可能又有保存，不能用过时的候选程序替换当前服务。
			next, err := src.snapshot()
			if err != nil {
				fmt.Fprintf(stderr, "读取文件失败: %v\n", err)
				pending, deadline = true, time.Now().Add(time.Second)
				continue
			}
			if next != last {
				last, pending, deadline = next, true, time.Now().Add(opts.Debounce)
				continue
			}
			current.stop(stderr)
			if ctx.Err() != nil {
				return nil
			}
			if err := current.start(dir, binary, args, opts.StopTimeout, stdout, stderr); err != nil {
				fmt.Fprintf(stderr, "启动失败，等待文件变化: %v\n", err)
				continue
			}
			slot = 1 - slot
			fmt.Fprintf(stdout, "已启动 %s 进程 pid=%d\n", name, current.pid)
		}
		select {
		case <-ctx.Done():
			return nil
		case err := <-current.done:
			fmt.Fprintf(stderr, "服务已退出，等待文件变化: %v\n", err)
			current = service{}
		case <-tick.C:
			next, err := src.snapshot()
			if err != nil {
				fmt.Fprintf(stderr, "读取文件失败: %v\n", err)
			} else if next != last {
				last, pending, deadline = next, true, time.Now().Add(opts.Debounce)
			}
		}
	}
	return nil
}
