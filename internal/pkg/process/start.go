package process

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// IsBackgroundChild 判断当前进程是否由 start 或 restart 派生。
func IsBackgroundChild() bool {
	return os.Getenv("BFF_LISTEN_PIPE") == "3"
}

// NotifyListening 通过专用管道通知父进程，当前子进程已成功监听端口。
// 这样即使占用目标端口的其他服务通过健康检查，也不会误判为启动成功。
func NotifyListening() error {
	if !IsBackgroundChild() {
		return nil
	}
	f := os.NewFile(3, "listen-pipe")
	if f == nil {
		return errors.New("invalid startup pipe")
	}
	defer f.Close()
	_, err := f.Write([]byte{1})
	return err
}

func (m *Manager) Start(ctx context.Context, file, env string) (int, error) {
	if pid, err := m.PID(); err != nil {
		return 0, err
	} else if pid != 0 {
		return 0, fmt.Errorf("already running pid=%d", pid)
	}
	if err := m.prepare(); err != nil {
		return 0, err
	}
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	log, err := os.OpenFile(m.runtime.LogFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return 0, err
	}
	defer log.Close()
	reader, writer, err := os.Pipe()
	if err != nil {
		return 0, err
	}
	defer reader.Close()
	ctx, cancel := context.WithTimeout(ctx, m.server.StartupTimeout)
	defer cancel()
	cmd := exec.Command(exe, "serve", "--config", file, "--env", env)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	// Stdin 保持为 nil 时，子进程的标准输入会连接到 os.DevNull。
	cmd.Stdout, cmd.Stderr = log, log
	cmd.ExtraFiles = []*os.File{writer}
	cmd.Env = append(os.Environ(), "BFF_LISTEN_PIPE=3")
	err = cmd.Start()
	writer.Close()
	if err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	if err = m.waitHealthy(ctx, reader, pid); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return 0, fmt.Errorf("start failed (see %s): %w", m.runtime.LogFile, err)
	}
	return pid, cmd.Process.Release()
}

func (m *Manager) waitHealthy(ctx context.Context, reader *os.File, pid int) error {
	stop := context.AfterFunc(ctx, func() { reader.Close() })
	defer stop()
	var ack [1]byte
	if _, err := io.ReadFull(reader, ack[:]); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("serve exited before listening")
	}
	host, port, err := net.SplitHostPort(m.server.Addr)
	if err != nil {
		return err
	}
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	url := "http://" + net.JoinHostPort(host, port) + "/healthz"
	client := http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true},
		Timeout:       time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		healthy := err == nil && resp.StatusCode == http.StatusOK
		if err == nil {
			resp.Body.Close()
		}
		current, err := m.PID()
		if err != nil {
			return err
		}
		if current != pid {
			return errors.New("serve lost PID lock")
		}
		if healthy {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
