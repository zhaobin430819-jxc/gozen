package scaffold

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"gozen.com/framework"
	"gozen.com/framework/internal/pkg/bffname"
	"gozen.com/framework/internal/pkg/codegen"
)

const sharedMiddleware = "internal/bff/middleware"

// 保留已有的包说明，旧项目缺少目录时随本次生成一起补齐。
func (f files) middlewareDoc(root *os.Root, dir string) error {
	name := dir + "/doc.go"
	info, err := root.Lstat(name)
	if err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s 必须是普通文件", name)
		}
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	src := sharedMiddleware
	if dir != sharedMiddleware {
		src = "internal/bff/web_bff/middleware"
	}
	data, err := gozen.Skeleton.ReadFile(src + "/doc.go")
	if err != nil {
		return err
	}
	f[name] = data
	return nil
}

func Middleware(dir, name string, shared bool, bff string) (string, error) {
	if shared == (bff != "") {
		return "", fmt.Errorf("请指定 --shared 或 --bff <端名>，两者只能选一个")
	}
	if err := codegen.CheckName(name); err != nil {
		return "", err
	}
	if name == "doc" {
		return "", fmt.Errorf("doc.go 用于包说明，请换一个中间件名称")
	}
	root, closeProject, err := codegen.OpenProject(dir)
	if err != nil {
		return "", err
	}
	defer closeProject()
	if _, err := ProjectPath(root); err != nil {
		return "", err
	}
	base := sharedMiddleware
	if !shared {
		bff = strings.TrimSuffix(bff, "_bff") + "_bff"
		if !bffname.Valid(bff) {
			return "", fmt.Errorf("无效的 BFF 名称")
		}
		info, err := root.Lstat("internal/bff/" + bff + "/router")
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("找不到 %s 的路由目录，请先创建该端", bff)
		}
		base = "internal/bff/" + bff + "/middleware"
	}
	out := files{}
	if err := out.middlewareDoc(root, base); err != nil {
		return "", err
	}
	file := base + "/" + name + ".go"
	if err := out.render(file, "bff/middleware.go.tmpl", strings.ToUpper(name[:1])+name[1:]); err != nil {
		return "", err
	}
	if err := out.write(root); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return "", fmt.Errorf("%s 已存在，拒绝覆盖: %w", file, err)
		}
		return "", err
	}
	return file, nil
}
