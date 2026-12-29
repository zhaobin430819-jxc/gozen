package bootstrap

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"gozen.com/framework/internal/config"
)

func TestStorageLifecycle(t *testing.T) {
	dir := t.TempDir()
	c := config.Config{File: filepath.Join(dir, "c.yaml"), Env: "test", Storage: config.Storage{Root: "objects", MaxBytes: 8}}
	open := func() *Resources {
		t.Helper()
		r, err := Open(t.Context(), "web_bff", c, slog.Default())
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := open()
	if r.Storage != nil {
		t.Fatal("关闭时装配了存储")
	}
	if _, err := os.Stat(filepath.Join(dir, "objects")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	r.Close()
	c.Storage.Enabled = true
	r = open()
	if err := r.Storage.Put(t.Context(), "sample", []byte("value")); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Storage.Get(t.Context(), "sample"); err == nil {
		t.Fatal("存储未关闭")
	}
	r = open()
	defer r.Close()
	if v, err := r.Storage.Get(t.Context(), "sample"); err != nil || string(v) != "value" {
		t.Fatal(err)
	}
	c.Storage.Root = "objects/test/web_bff/sample"
	if _, err := Open(t.Context(), "web_bff", c, slog.Default()); err == nil {
		t.Fatal("目录无效时应拒绝启动")
	}
}
