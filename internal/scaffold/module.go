package scaffold

import (
	"os"
	"strings"

	"gozen.com/framework/internal/pkg/codegen"
)

type spec struct {
	Path, Module, Title, BFF string
}

func describe(root *os.Root, name string) (spec, error) {
	if err := codegen.CheckName(name); err != nil {
		return spec{}, err
	}
	path, err := ProjectPath(root)
	if err != nil {
		return spec{}, err
	}
	return spec{Path: path, Module: name, Title: strings.ToUpper(name[:1]) + name[1:]}, nil
}

func Module(dir, name string) error {
	root, closeProject, err := codegen.OpenProject(dir)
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
