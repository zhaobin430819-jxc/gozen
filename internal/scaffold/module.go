package scaffold

import (
	"fmt"
	"go/token"
	"os"
	"regexp"
	"strings"

	"golang.org/x/mod/module"
)

type spec struct {
	Path, Module, Title, BFF string
}

var moduleName = regexp.MustCompile(`^[a-z][a-z0-9]*$`)

func describe(root *os.Root, name string) (spec, error) {
	if !moduleName.MatchString(name) || token.IsKeyword(name) || name == "main" || name == "init" || name == "testdata" || name == "vendor" || name == "internal" {
		return spec{}, fmt.Errorf("模块名 %q 无效，请使用以小写字母开头的小写字母和数字，避开 Go 保留名称", name)
	}
	if err := module.CheckImportPath(name); err != nil {
		return spec{}, fmt.Errorf("模块名 %q 不能用于 Go 导入路径: %w", name, err)
	}
	path, err := ProjectPath(root)
	if err != nil {
		return spec{}, err
	}
	return spec{Path: path, Module: name, Title: strings.ToUpper(name[:1]) + name[1:]}, nil
}

func Module(dir, name string) error {
	root, closeProject, err := openForGeneration(dir)
	if err != nil {
		return err
	}
	defer closeProject()
	s, err := describe(root, name)
	if err != nil {
		return err
	}
	base := "internal/module/" + name
	out := files{}
	for target, source := range map[string]string{
		"module.go":               "module",
		"model/" + name + ".go":   "model",
		"repository/memory.go":    "repository",
		"service/" + name + ".go": "service",
		"module_test.go":          "test",
	} {
		if err := out.render(base+"/"+target, "module/"+source+".go.tmpl", s); err != nil {
			return err
		}
	}
	return out.write(root, base)
}
