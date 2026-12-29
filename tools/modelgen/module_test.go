package main

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"
)

func TestRepositoryMethods(t *testing.T) {
	spec := repositorySpec{Path: "example.com/shop/v2", Module: "user", Name: "Event"}
	src, err := spec.render()
	if err != nil || strings.Contains(string(src), "ByKey") || strings.Contains(string(src), ".Delete(") || strings.Contains(string(src), ".Updates(") {
		t.Fatalf("无主键表不能生成按键写操作: %v\n%s", err, src)
	}
	spec.Keys = []keyField{{"Day", "time.Time", "day"}, {"ID", "int64", "id"}}
	spec.TimeKey = true
	src, err = spec.render()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"time"`, "Value: key.Day", "Value: key.ID", "r.byKey(ctx, key).Updates", "r.byKey(ctx, key).Delete"} {
		if !strings.Contains(string(src), want) {
			t.Fatalf("生成仓储缺少 %s\n%s", want, src)
		}
	}
}

func TestInstallProtectsManualFiles(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	const dest = "internal/module/user"
	const repo = "repository/users.gen.go"
	for _, dir := range []string{"stage/model", "stage/repository", dest + "/repository"} {
		if err := root.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	files := []string{"model/users.gen.go", repo}
	for _, file := range files {
		if err := root.WriteFile("stage/"+file, []byte("生成内容"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := root.WriteFile(dest+"/"+repo, []byte("手写内容"), 0644); err != nil {
		t.Fatal(err)
	}
	install := func() error { return installModule(root, "example.com/shop", "stage", dest, files) }
	if err := install(); err == nil || !strings.Contains(err.Error(), "手写文件") {
		t.Fatal("应拒绝覆盖同名手写文件", err)
	}
	if _, err := root.Stat(dest + "/model/users.gen.go"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("检查冲突前不应更新模型", err)
	}
	if err := root.Symlink("repository", dest+"/model"); err != nil {
		t.Fatal(err)
	}
	if err := install(); err == nil || !strings.Contains(err.Error(), "符号链接") {
		t.Fatal("应拒绝目录链接", err)
	}
}
