package app

import (
	"context"
	"log/slog"
	"reflect"
	"time"

	"gozen.com/framework/internal/config"
)

const reloadTimeout = 5 * time.Second

type reloadResult struct {
	level  slog.Level
	reason string
}

func (a *Application) watchLog(parent context.Context, level *slog.LevelVar, audit *slog.Logger) func() {
	return watchLevel(parent, a.Config.Log.ReloadInterval, level, audit, a.reloadLevel)
}

// 文件系统调用可能无法取消。只允许一个读取任务在途，超时结果丢弃，停机无需等待它。
func watchLevel(parent context.Context, interval time.Duration, level *slog.LevelVar, audit *slog.Logger, read func() (slog.Level, string)) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		results := make(chan reloadResult, 1)
		var pending bool
		var deadline <-chan time.Time
		lastFailure := ""
		for {
			var result reloadResult
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if pending {
					continue
				}
				pending = true
				deadline = time.After(reloadTimeout)
				go func() {
					next, reason := read()
					results <- reloadResult{next, reason}
				}()
				continue
			case <-deadline:
				deadline = nil
				result.reason = "read_timeout"
			case result = <-results:
				pending = false
				if deadline == nil {
					continue
				}
				deadline = nil
			}
			if ctx.Err() != nil {
				return
			}
			if result.reason != "" {
				if lastFailure != result.reason {
					audit.Warn("configuration reload rejected", "reason", result.reason)
				}
				lastFailure = result.reason
				continue
			}
			old := level.Level()
			if old != result.level {
				level.Set(result.level)
				audit.Info("log.level updated", "from", old.String(), "to", result.level.String())
			} else if lastFailure != "" {
				audit.Info("configuration restored", "level_current", old.String())
			}
			lastFailure = ""
		}
	}()
	return func() { cancel(); <-done }
}

func (a *Application) reloadLevel() (slog.Level, string) {
	candidate, err := config.Load(a.name, a.opts)
	if err != nil {
		return 0, "invalid_configuration"
	}
	var next slog.Level
	if err := next.UnmarshalText([]byte(candidate.Log.Level)); err != nil {
		return 0, "invalid_configuration"
	}
	// 仅忽略白名单字段，未来新增字段默认要求重启。
	candidate.Log.Level = a.Config.Log.Level
	if !reflect.DeepEqual(candidate, a.Config) {
		return 0, "restart_required"
	}
	return next, ""
}
