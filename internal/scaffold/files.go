// scaffold 包从内嵌骨架生成独立项目和增量文件。
package scaffold

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"go/format"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"
	"text/template"
)

// 模板与项目骨架均按文件列出，避免无关文件随命令分发。
//
//go:embed templates/project/Makefile.tmpl templates/project/README.md.tmpl templates/project/config.yaml.tmpl
//go:embed templates/project/worker.yaml.tmpl
//go:embed templates/module/model.go.tmpl templates/module/module.go.tmpl templates/module/repository.go.tmpl
//go:embed templates/module/service.go.tmpl templates/module/test.go.tmpl
//go:embed templates/bff/dto.go.tmpl templates/bff/handler.go.tmpl templates/bff/service.go.tmpl
//go:embed templates/bff/router.go.tmpl templates/bff/routes.go.tmpl templates/bff/test.go.tmpl
var templates embed.FS

type files map[string][]byte

// 锁定项目根目录本身，避免锁文件被删除或替换。关闭描述符或进程退出时自动释放。
// 从检查项目、分配端口到完成写入或回滚，所有生成命令共用这一把锁。
func openForGeneration(dir string) (*os.Root, func(), error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	lock, err := root.Open(".")
	if err != nil {
		root.Close()
		return nil, nil, err
	}
	closeProject := func() {
		lock.Close()
		root.Close()
	}
	for {
		err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		closeProject()
		return nil, nil, fmt.Errorf("锁定项目目录失败: %w", err)
	}
	return root, closeProject, nil
}

func (f files) render(name, source string, data any) error {
	if _, exists := f[name]; exists {
		return fmt.Errorf("生成路径重复: %s", name)
	}
	raw, err := templates.ReadFile("templates/" + source)
	if err != nil {
		return err
	}
	t, err := template.New(source).Option("missingkey=error").Parse(string(raw))
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := t.Execute(&out, data); err != nil {
		return err
	}
	f[name] = out.Bytes()
	return nil
}

// 所有文件预先格式化。只允许新建文件，失败时仅移除本次创建的文件及空目录。
func (f files) write(root *os.Root, exclusive ...string) (err error) {
	for _, dir := range exclusive {
		if _, e := root.Lstat(dir); e == nil {
			return fmt.Errorf("%s 已存在，拒绝覆盖", dir)
		} else if !errors.Is(e, fs.ErrNotExist) {
			return e
		}
	}
	names := slices.Sorted(maps.Keys(f))
	for _, name := range names {
		if strings.HasSuffix(name, ".go") {
			f[name], err = format.Source(f[name])
			if err != nil {
				return fmt.Errorf("格式化 %s 失败: %w", name, err)
			}
		}
	}
	var created []string
	defer func() {
		if err != nil {
			for _, name := range slices.Backward(created) {
				err = errors.Join(err, root.Remove(name))
			}
		}
	}()
	for _, name := range names {
		dir := "."
		for _, part := range strings.Split(path.Dir(name), "/") {
			dir = path.Join(dir, part)
			info, e := root.Lstat(dir)
			switch {
			case errors.Is(e, fs.ErrNotExist):
				if err = root.Mkdir(dir, 0755); err != nil {
					return err
				}
				created = append(created, dir)
			case e != nil:
				return e
			case !info.IsDir():
				return fmt.Errorf("%s 必须是目录且不能是符号链接", dir)
			}
		}
		file, e := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if e != nil {
			return e
		}
		created = append(created, name)
		_, e = file.Write(f[name])
		if err = errors.Join(e, file.Close()); err != nil {
			return err
		}
	}
	return nil
}
