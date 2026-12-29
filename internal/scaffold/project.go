package scaffold

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"gozen.com/framework"
	"gozen.com/framework/internal/pkg/banner"
	"gozen.com/framework/internal/pkg/codegen"
)

const sourceModule = "gozen.com/framework"

func checkProjectPath(name string) error {
	if err := module.CheckPath(name); err != nil {
		return fmt.Errorf("无效的 Go 模块路径: %w", err)
	}
	// 生成的所有包都要在模块路径下追加导入路径，末尾的 vendor 同样会改变导入语义。
	if slices.Contains(strings.Split(name, "/"), "vendor") {
		return fmt.Errorf("Go 模块路径 %q 不能包含独立的 vendor 目录", name)
	}
	return nil
}

// Init 生成独立 Go Module。启动脚手架不依赖工作目录中的源代码、Git 或网络。
func Init(dir, modulePath string) error {
	if err := checkProjectPath(modulePath); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	root, closeProject, err := codegen.OpenProject(dir)
	if err != nil {
		return err
	}
	defer closeProject()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return fmt.Errorf("初始化需要空目录，%s 已有文件", dir)
	}

	// 新项目使用框架默认横幅，不把本地自定义内容打包进生成器。
	out := files{"banner.txt": []byte(banner.Default)}
	err = fs.WalkDir(gozen.Skeleton, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := gozen.Skeleton.ReadFile(name)
		if err != nil {
			return err
		}
		switch {
		case name == "go.mod":
			mod, err := modfile.Parse(name, data, nil)
			if err != nil {
				return err
			}
			if err := mod.AddModuleStmt(modulePath); err != nil {
				return err
			}
			// 生成项目不包含 CLI，YAML 库仅由框架已有依赖间接引入。
			req := make([]*modfile.Require, 0, len(mod.Require))
			for _, r := range mod.Require {
				indirect := r.Indirect || r.Mod.Path == "go.yaml.in/yaml/v3"
				req = append(req, &modfile.Require{Mod: r.Mod, Indirect: indirect})
			}
			mod.SetRequireSeparateIndirect(req)
			data, err = mod.Format()
			if err != nil {
				return err
			}
		case strings.HasSuffix(name, ".go"):
			data = rewriteImports(data, modulePath)
		}
		out[name] = data
		return nil
	})
	if err != nil {
		return err
	}
	for _, name := range []string{"Makefile", "README.md"} {
		if err := out.render(name, "project/"+name+".tmpl", modulePath); err != nil {
			return err
		}
	}
	for i, name := range []string{"web_bff", "app_bff"} {
		if err := out.configs(name, 8180+i, true); err != nil {
			return err
		}
	}
	// 按模块路径隔离共享 Redis 上不同项目的示例队列。
	namespace := fmt.Sprintf("jobs-%x", sha256.Sum256([]byte(modulePath)))[:21]
	for _, env := range environments {
		file := env.name
		if file == "local" {
			file = "local.example"
		}
		values := struct{ Namespace, Env string }{namespace + "-" + env.name, env.name}
		if err := out.render("configs/worker/"+file+".yaml", "project/worker.yaml.tmpl", values); err != nil {
			return err
		}
	}
	return out.write(root)
}

func rewriteImports(src []byte, modulePath string) []byte {
	return bytes.ReplaceAll(src, []byte(`"`+sourceModule+"/"), []byte(`"`+modulePath+"/"))
}

// ProjectPath 核对目标项目并读取其模块声明，供增量生成、开发和构建共用。
func ProjectPath(root *os.Root) (string, error) {
	data, err := root.ReadFile("go.mod")
	if err != nil {
		return "", fmt.Errorf("请在 GoZen 项目根目录运行: %w", err)
	}
	mod, err := modfile.Parse("go.mod", data, nil)
	if err != nil || mod.Module == nil {
		return "", fmt.Errorf("go.mod 中缺少有效的模块路径")
	}
	if err := checkProjectPath(mod.Module.Mod.Path); err != nil {
		return "", err
	}
	for _, name := range []string{"internal/app/application.go", "internal/pkg/bffname/name.go"} {
		if info, err := root.Lstat(name); err != nil || !info.Mode().IsRegular() {
			return "", fmt.Errorf("缺少 %s，请使用 v0.3.0 或后续版本的 GoZen 项目", name)
		}
	}
	return mod.Module.Mod.Path, nil
}
