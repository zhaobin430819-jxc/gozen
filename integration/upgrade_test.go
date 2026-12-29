//go:build integration && upgrade

package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestUpgradeRollback 复用旧版生产配置及运行目录，逐端验证替换和回退。
func TestUpgradeRollback(t *testing.T) {
	work := os.Getenv("GOZEN_UPGRADE_DIR")
	baseVersion := os.Getenv("GOZEN_BASE_VERSION")
	if work == "" || baseVersion == "" {
		t.Fatal("请通过 make test-upgrade 运行")
	}
	for _, name := range []string{"web_bff", "app_bff"} {
		t.Run(name, func(t *testing.T) {
			prefix := strings.ToUpper(name)
			dir := t.TempDir()
			b := &instance{t: t, addr: address(t), file: filepath.Join(work, baseVersion, "old", "configs", name, "prod.yaml"), log: filepath.Join(dir, name+".log")}
			b.env = []string{"GIN_MODE=release", prefix + "_MYSQL_ENABLED=false", prefix + "_REDIS_ENABLED=false", prefix + "_SERVER_ADDR=" + b.addr, prefix + "_RUNTIME_RUN_DIR=" + dir, prefix + "_RUNTIME_LOG_FILE=" + b.log, prefix + "_RUNTIME_PID_FILE=" + filepath.Join(dir, name+".pid")}
			type build struct{ bin, version, commit string }
			base := build{filepath.Join(baseVersion, "old", "bin"), baseVersion, os.Getenv("GOZEN_BASE_COMMIT")}
			candidate := build{"new", os.Getenv("VERSION"), os.Getenv("COMMIT")}
			for _, step := range []build{base, candidate, base} {
				t.Run(step.version, func(t *testing.T) {
					b.t = t
					b.exe = filepath.Join(work, step.bin, name)
					want := name + " " + step.version + " commit=" + step.commit + " built="
					if !strings.HasPrefix(b.run("version", b.file, true), want) {
						t.Fatal("版本不符")
					}
					b.run("start", b.file, true)
					t.Cleanup(func() { b.run("stop", b.file, true) })
					b.run("status", b.file, true)
					b.probe("/healthz", 200)
					b.probe("/readyz", 200)
					if name == "web_bff" {
						b.hello("GET", "/api/web/v1/hello?name=Ada&lang=en", "", "Hello, Ada!")
					} else {
						b.hello("POST", "/api/app/v1/hello", "{}", "你好，世界！")
					}
					b.run("stop", b.file, true)
					if !strings.Contains(b.run("status", b.file, false), "stopped pid=0") {
						t.Fatal("进程未停止")
					}
				})
			}
		})
	}
}
