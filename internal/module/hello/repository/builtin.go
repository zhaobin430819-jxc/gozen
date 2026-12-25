package repository

import (
	"context"

	"gozen.com/framework/internal/module/hello/model"
)

// Builtin 为示例提供只读数据，启动时无需导入业务表。
type Builtin struct{}

func NewBuiltin() *Builtin { return &Builtin{} }

func (*Builtin) FindByLang(ctx context.Context, lang string) (model.Template, bool, error) {
	if err := ctx.Err(); err != nil {
		return model.Template{}, false, err
	}
	switch lang {
	case "zh":
		return model.Template{Lang: lang, Prefix: "你好，", DefaultName: "世界", Suffix: "！"}, true, nil
	case "en":
		return model.Template{Lang: lang, Prefix: "Hello, ", DefaultName: "World", Suffix: "!"}, true, nil
	default:
		return model.Template{}, false, nil
	}
}
