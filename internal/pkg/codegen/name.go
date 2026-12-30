// codegen 包统一脚手架和数据库生成工具的命名规则。
package codegen

import (
	"fmt"
	"go/token"
	"regexp"

	"golang.org/x/mod/module"
)

var pattern = regexp.MustCompile(`^[a-z][a-z0-9]*$`)

func CheckName(name string) error {
	if !pattern.MatchString(name) || token.IsKeyword(name) || name == "main" || name == "init" || name == "testdata" || name == "vendor" || name == "internal" {
		return fmt.Errorf("名称 %q 无效，请使用以小写字母开头的小写字母和数字，避开 Go 保留名称", name)
	}
	if err := module.CheckImportPath(name); err != nil {
		return fmt.Errorf("名称 %q 不能用于 Go 导入路径: %w", name, err)
	}
	return nil
}
