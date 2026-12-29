package app

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/logger"
)

func TestLogReload(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		path := filepath.Join(dir, name+".yaml")
		if err := os.WriteFile(path, []byte(body+"\nmysql: {enabled: false}\nredis: {enabled: false}"), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("shared", "log: {level: info}")
	webPath := write("web", "includes: [shared.yaml]\nlog: {reloadInterval: 1s}")
	appPath := write("app", "log: {level: warn, reloadInterval: 1s}")
	synctest.Test(t, func(t *testing.T) {
		var records bytes.Buffer
		audit := slog.New(slog.NewTextHandler(&records, nil))
		start := func(name, path string) *slog.Logger {
			a, err := newApplication(name, config.Options{File: path}, nil)
			if err != nil {
				t.Fatal(err)
			}
			var level slog.LevelVar
			log := logger.NewWithLevel(a.Config.Log, io.Discard, &level).With("service", name)
			t.Cleanup(a.watchLog(t.Context(), &level, audit))
			return log
		}
		web := start("web_bff", webPath)
		app := start("app_bff", appPath)
		synctest.Wait()
		check := func(body string, want slog.Level) {
			write("shared", body)
			time.Sleep(time.Second)
			synctest.Wait()
			if !web.Enabled(t.Context(), want) || web.Enabled(t.Context(), want-1) || app.Enabled(t.Context(), slog.LevelInfo) || !app.Enabled(t.Context(), slog.LevelWarn) {
				t.Fatalf("日志级别异常 %s", records.String())
			}
		}
		check("log: {level: debug}", slog.LevelDebug)
		check("log: {level: secret-value}", slog.LevelDebug)
		check("log: [", slog.LevelDebug)
		for _, value := range []string{"{}", "null", "[]", "false", "123"} {
			check("log: {level: "+value+"}", slog.LevelDebug)
		}
		check("log: {level: error, format: json}", slog.LevelDebug)
		check("log: {level: debug}", slog.LevelDebug)
		check("log: {level: info}", slog.LevelInfo)
		out := records.String()
		if strings.Contains(out, "secret-value") || strings.Count(out, "invalid_configuration") != 1 || strings.Count(out, "log.level updated") != 2 || !strings.Contains(out, "restart_required") || !strings.Contains(out, "configuration restored") {
			t.Fatal(out)
		}
	})
}

func TestReloadInterval(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.yaml")
	if err := os.WriteFile(path, []byte("log: {level: info}\nmysql: {enabled: false}\nredis: {enabled: false}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"", "-1s", "999ms", "2s"} {
		t.Setenv("WEB_BFF_LOG_RELOAD_INTERVAL", value)
		cfg, err := config.Load("web_bff", config.Options{File: path})
		if (err == nil) != (value == "" || value == "2s") || value == "" && cfg.Log.ReloadInterval != 0 || value == "2s" && cfg.Log.ReloadInterval != 2*time.Second {
			t.Fatalf("%q: %v %v", value, cfg.Log, err)
		}
	}
}

func TestReloadRejectsPipe(t *testing.T) {
	dir := t.TempDir()
	pipe := filepath.Join(dir, "pipe.yaml")
	if err := syscall.Mkfifo(pipe, 0600); err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(dir, "main.yaml")
	if err := os.WriteFile(main, []byte("includes: [pipe.yaml]\nmysql: {enabled: false}\nredis: {enabled: false}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{pipe, main} {
		_, err := config.Load("web_bff", config.Options{File: path})
		if err == nil || !strings.Contains(err.Error(), "regular file") {
			t.Fatalf("%s: %v", path, err)
		}
	}
}

func TestReloadBlockedRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var records bytes.Buffer
		audit := slog.New(slog.NewTextHandler(&records, nil))
		var level slog.LevelVar
		calls := 0
		release := make(chan struct{})
		stop := watchLevel(t.Context(), time.Second, &level, audit, func() (slog.Level, string) {
			calls++
			<-release
			return slog.LevelError, ""
		})
		synctest.Wait()
		time.Sleep(reloadTimeout + 3*time.Second)
		synctest.Wait()
		if calls != 1 || strings.Count(records.String(), "read_timeout") != 1 {
			t.Errorf("读取次数 %d，日志 %s", calls, records.String())
		}
		release <- struct{}{}
		synctest.Wait()
		if level.Level() != slog.LevelInfo {
			t.Error("超时结果不应生效")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if calls != 2 {
			t.Error("读取结束后未继续轮询")
		}
		stop()
		close(release)
		synctest.Wait()
		if level.Level() != slog.LevelInfo {
			t.Error("停机后不应更新")
		}
	})
}
