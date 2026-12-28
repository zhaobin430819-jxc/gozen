package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

type Runtime struct {
	StopTimeout              time.Duration
	RunDir, PIDFile, LogFile string
}

func runtimeDefaults(name string) map[string]any {
	return map[string]any{
		"runtime.stopTimeout": "0s",
		"runtime.runDir":      "../../run/" + name,
		"runtime.pidFile":     "",
		"runtime.logFile":     "",
	}
}

func (r *Runtime) resolve(name, abs string, budget time.Duration) error {
	resolve := func(p string) string {
		if filepath.IsAbs(p) {
			return filepath.Clean(p)
		}
		return filepath.Join(filepath.Dir(abs), p)
	}

	if strings.TrimSpace(r.RunDir) == "" {
		return errors.New("runtime.runDir is required")
	}
	r.RunDir = resolve(r.RunDir)
	if r.PIDFile == "" {
		r.PIDFile = filepath.Join(r.RunDir, name+".pid")
	}
	if r.LogFile == "" {
		r.LogFile = filepath.Join(r.RunDir, name+".log")
	}
	r.PIDFile, r.LogFile = resolve(r.PIDFile), resolve(r.LogFile)
	if r.StopTimeout == 0 {
		r.StopTimeout = budget
	}
	return nil
}

func (r Runtime) validate(file string, budget time.Duration) error {
	if budget <= 0 {
		return errors.New("server.shutdownTimeout, health.timeout and health.closeTimeout must be positive and fit the shutdown budget")
	}
	if r.StopTimeout < budget {
		return fmt.Errorf("runtime.stopTimeout must be zero or at least %s", budget)
	}

	if r.PIDFile+".lock" == file || r.PIDFile == r.LogFile || r.PIDFile == file || r.LogFile == file || r.PIDFile == r.RunDir || r.LogFile == r.RunDir || r.LogFile == r.PIDFile+".lock" {
		return errors.New("runtime paths must be distinct")
	}
	return nil
}

// stopBudget 为排空、探测退出和组件关闭分别预留时间，另留五秒处理日志和进程退出。
func (c Config) stopBudget() time.Duration {
	total := 5 * time.Second
	for _, d := range []time.Duration{c.Server.ShutdownTimeout, c.Health.Timeout, c.Health.CloseTimeout} {
		if d <= 0 || total+d <= total {
			return 0
		}
		total += d
	}
	return total
}
