package storage

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestLocalIsolationAndLimits(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	open := func(name string) *Local {
		t.Helper()
		store, err := Open(dir, "test", name, 4)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { store.Close() })
		return store
	}
	web, app := open("web_bff"), open("app_bff")
	for _, key := range []string{"", "..", "../app_bff/name", "/path", "a/b", "a\\b", ".tmp-123", "A"} {
		if !errors.Is(web.Put(ctx, key, nil), ErrInvalidKey) || !errors.Is(web.Delete(ctx, key), ErrInvalidKey) {
			t.Fatal(key)
		}
		if _, err := web.Get(ctx, key); !errors.Is(err, ErrInvalidKey) {
			t.Fatal(key, err)
		}
	}
	if err := web.Put(ctx, "demo.txt", []byte("good")); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Get(ctx, "demo.txt"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := web.Put(ctx, "demo.txt", []byte("large")); !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if !errors.Is(web.Put(stopped, "demo.txt", nil), context.Canceled) || !errors.Is(web.Delete(stopped, "demo.txt"), context.Canceled) {
		t.Fatal("未响应取消")
	}
	if data, err := web.Get(ctx, "demo.txt"); err != nil || string(data) != "good" {
		t.Fatal(data, err)
	}
	base := filepath.Join(dir, "test", "web_bff")
	if err := os.Symlink("../app_bff/name", filepath.Join(base, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := web.Get(ctx, "link"); !errors.Is(err, ErrInvalidKey) {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "large"), []byte("large"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := web.Get(ctx, "large"); !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
	for range 2 {
		if err := web.Delete(ctx, "demo.txt"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLocalRejectsDirectoryAliases(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir, "test", "web_bff", 8)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = os.Symlink("web_bff", filepath.Join(dir, "test", "app_bff")); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink("test", filepath.Join(dir, "stage")); err != nil {
		t.Fatal(err)
	}
	for _, scope := range [][2]string{{"test", "app_bff"}, {"stage", "web_bff"}, {".", "web_bff"}, {"test", "../web_bff"}} {
		if alias, err := Open(dir, scope[0], scope[1], 8); err == nil {
			alias.Close()
			t.Fatal("不应接受目录别名", scope)
		}
	}
	if err = store.root.Mkdir("dir", 0700); err != nil {
		t.Fatal(err)
	}
	if err = store.Delete(t.Context(), "dir"); !errors.Is(err, ErrInvalidKey) {
		t.Fatal(err)
	}
	if err = store.Put(t.Context(), "dir", nil); err == nil {
		t.Fatal("不能覆盖目录")
	}
	if entries, err := os.ReadDir(store.root.Name()); err != nil || len(entries) != 1 || entries[0].Name() != "dir" {
		t.Fatal("替换失败后未清理", err)
	}
}

func TestLocalConcurrentReplace(t *testing.T) {
	store, err := Open(t.TempDir(), "test", "web_bff", 65536)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			data := bytes.Repeat([]byte{byte(i)}, 65536)
			if err := store.Put(t.Context(), "shared", data); err != nil {
				t.Error(err)
				return
			}
			got, err := store.Get(t.Context(), "shared")
			if err != nil || len(got) != len(data) || bytes.Count(got, got[:1]) != len(data) {
				t.Error("读取到不完整的文件", err)
			}
		})
	}
	wg.Wait()
	entries, err := os.ReadDir(store.root.Name())
	if err != nil || len(entries) != 1 || entries[0].Name() != "shared" {
		t.Fatal("临时文件未清理", err)
	}
}

func TestLocalEnvironmentCase(t *testing.T) {
	dir := t.TempDir()
	first, err := Open(dir, "prod", "web_bff", 8)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if err = first.Put(t.Context(), "file", []byte("prod")); err != nil {
		t.Fatal(err)
	}
	if other, err := Open(dir, "Prod", "web_bff", 8); err == nil {
		defer other.Close()
		_, err = other.Get(t.Context(), "file")
		t.Errorf("接受了大写环境名，读到了 prod 的文件 %v", err == nil)
	}
	// 兼容已有目录时也不能让小写配置读到旧的大写目录。
	previous := t.TempDir()
	if err = os.Mkdir(filepath.Join(previous, "Prod"), 0700); err != nil {
		t.Fatal(err)
	}
	if other, err := Open(previous, "prod", "web_bff", 8); err == nil {
		other.Close()
		a, err := os.Stat(filepath.Join(previous, "Prod"))
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.Stat(filepath.Join(previous, "prod"))
		if err != nil {
			t.Fatal(err)
		}
		if os.SameFile(a, b) {
			t.Error("小写环境复用了已有大写目录")
		}
	}
}
