package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gozen.com/framework/internal/module/hello/dto"
	"gozen.com/framework/internal/module/hello/model"
)

// Hello 是 Web 和 App 共享的服务契约。
type Hello interface {
	Greet(context.Context, dto.GreetInput) (dto.Greeting, error)
}

// 仓储接口由使用方定义。第二个返回值区分模板不存在和查询失败。
type templateRepository interface {
	FindByLang(context.Context, string) (model.Template, bool, error)
}

var ErrTemplateNotFound = errors.New("问候模板不存在")

type hello struct{ templates templateRepository }

func NewHello(templates templateRepository) Hello { return &hello{templates: templates} }

// Greet 统一处理默认语言、空白姓名和问候语拼接。
func (s *hello) Greet(ctx context.Context, in dto.GreetInput) (dto.Greeting, error) {
	lang := in.Lang
	if lang == "" {
		lang = "zh"
	}
	template, found, err := s.templates.FindByLang(ctx, lang)
	if err != nil {
		return dto.Greeting{}, fmt.Errorf("读取问候模板失败: %w", err)
	}
	if !found {
		return dto.Greeting{}, ErrTemplateNotFound
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = template.DefaultName
	}
	return dto.Greeting{Name: name, Lang: template.Lang, Message: template.Prefix + name + template.Suffix}, nil
}
