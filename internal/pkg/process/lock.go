// process 包通过独立的 PID 文件管理本机的 Unix 服务进程。
package process

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gozen.com/framework/internal/config"
)

type Manager struct {
	name    string
	runtime config.Runtime
	server  config.Server
}

func New(name string, r config.Runtime, s config.Server) *Manager {
	return &Manager{name, r, s}
}

func (m *Manager) prepare() error {
	for _, dir := range []string{m.runtime.RunDir, filepath.Dir(m.runtime.PIDFile), filepath.Dir(m.runtime.LogFile)} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	return nil
}

// Acquire 在重启时复用同一个锁文件，保持 inode 不变。
// 其他进程可通过 F_GETLK 向内核查询持有该记录锁的进程 PID。
func (m *Manager) Acquire() (func() error, error) {
	if err := m.prepare(); err != nil {
		return nil, err
	}
	path := m.runtime.PIDFile
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	lk := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: io.SeekStart}
	if err = syscall.FcntlFlock(f.Fd(), syscall.F_SETLK, &lk); err != nil {
		f.Close()
		return nil, fmt.Errorf("cannot lock %s (already running?): %w", path, err)
	}
	if err = f.Truncate(0); err == nil {
		_, err = f.WriteString(m.name)
	}
	if err == nil {
		err = writePID(path)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() error {
		return errors.Join(os.Remove(path), f.Close())
	}, nil
}

func writePID(path string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".pid-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = fmt.Fprintln(tmp, os.Getpid())
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// PID 在无人持锁时返回 0，即使磁盘上仍有旧的 PID 文件。
// 发送信号前必须核对锁持有者，避免误伤复用旧 PID 的进程。
func (m *Manager) PID() (int, error) {
	path := m.runtime.PIDFile
	f, err := os.OpenFile(path+".lock", os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	lk := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: io.SeekStart}
	if err = syscall.FcntlFlock(f.Fd(), syscall.F_GETLK, &lk); err != nil {
		return 0, err
	}
	if lk.Type == syscall.F_UNLCK {
		return 0, nil
	}
	name, err := io.ReadAll(io.LimitReader(f, 64))
	if err != nil {
		return 0, err
	}
	if string(name) != m.name {
		return 0, errors.New("lock belongs to another instance")
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 1 || pid != int(lk.Pid) {
		return 0, errors.New("PID does not match lock owner")
	}
	return pid, nil
}

func (m *Manager) wait(ctx context.Context, pid int, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		current, err := m.PID()
		if err != nil || current != pid {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (m *Manager) Stop(ctx context.Context, force bool) (int, error) {
	pid, err := m.PID()
	if pid == 0 || err != nil {
		return pid, err
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return pid, err
	}
	defer proc.Release()
	// 获取进程句柄后，每次发送信号前都要重新核对 PID，包括发送 SIGKILL 时。
	signal := func(sig syscall.Signal) error {
		current, e := m.PID()
		if e != nil || current != pid {
			return e
		}
		if e = proc.Signal(sig); errors.Is(e, os.ErrProcessDone) {
			return nil
		}
		return e
	}
	if err = signal(syscall.SIGTERM); err != nil {
		return pid, err
	}
	err = m.wait(ctx, pid, m.runtime.StopTimeout)
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil && force {
		if err = signal(syscall.SIGKILL); err == nil {
			err = m.wait(ctx, pid, 2*time.Second)
		}
	}
	return pid, err
}
