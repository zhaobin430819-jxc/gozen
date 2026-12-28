package tooling

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"syscall"
	"time"
)

type service struct {
	pid      int
	shutdown chan struct{}
	done     <-chan error
}

func (s *service) start(dir, binary string, args []string, timeout time.Duration, stdout, stderr io.Writer) error {
	cmd := exec.Command(binary, append([]string{"serve"}, args...)...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, stdout, stderr
	cmd.Env = append(cmd.Environ(), "BFF_LISTEN_PIPE=")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// 派生进程可能继承输出管道，主进程退出后不能无限等待管道关闭。
	cmd.WaitDelay = 500 * time.Millisecond
	if err := cmd.Start(); err != nil {
		return err
	}
	shutdown, done := make(chan struct{}), make(chan error, 1)
	*s = service{pid: cmd.Process.Pid, shutdown: shutdown, done: done}
	go func() { done <- supervise(cmd, shutdown, timeout) }()
	return nil
}

func (s *service) stop(stderr io.Writer) {
	if s.done == nil {
		return
	}
	close(s.shutdown)
	if err := <-s.done; err != nil {
		fmt.Fprintf(stderr, "服务退出: %v\n", err)
	}
	*s = service{}
}

// 独立于编译循环监控服务。主进程自行退出时也要清理同组的派生进程。
// 进程组号来自本次 Setpgid 创建的组，绝不从 PID 文件读取。
func supervise(cmd *exec.Cmd, shutdown <-chan struct{}, timeout time.Duration) error {
	pgid := cmd.Process.Pid
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	var result error
	select {
	case <-shutdown:
	case result = <-exited:
		exited = nil
	}

	// 组长退出不代表组内进程都已退出，仍需等到组消失或超时。
	signalGroup := func(sig syscall.Signal) error {
		err := syscall.Kill(-pgid, sig)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	termErr := signalGroup(syscall.SIGTERM)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	forced := false
	for {
		if exited == nil && errors.Is(syscall.Kill(-pgid, 0), syscall.ESRCH) {
			return errors.Join(result, termErr)
		}
		select {
		case result = <-exited:
			exited = nil
		case <-tick.C:
		case <-timer.C:
			if forced {
				return errors.Join(result, fmt.Errorf("进程组 %d 仍未消失", pgid))
			}
			killErr := signalGroup(syscall.SIGKILL)
			if exited != nil {
				<-exited
				exited = nil
			}
			result = errors.Join(result, fmt.Errorf("等待服务退出超时，强制结束进程组 %d", pgid), killErr)
			// 给系统留出回收孤儿进程的时间，避免在新服务启动时仍占用端口。
			forced = true
			timer.Reset(500 * time.Millisecond)
		}
	}
}
