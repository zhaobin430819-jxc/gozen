package service

import (
	"context"
	"errors"
	"testing"

	"gozen.com/framework/internal/module/hello/dto"
	"gozen.com/framework/internal/module/hello/model"
)

type testRepository struct{}

func (testRepository) FindByLang(ctx context.Context, lang string) (model.Template, bool, error) {
	if err := ctx.Err(); err != nil {
		return model.Template{}, false, err
	}
	if lang != "zh" {
		return model.Template{}, false, nil
	}
	return model.Template{Lang: lang, Prefix: "欢迎，", DefaultName: "访客", Suffix: "。"}, true, nil
}

func TestGreet(t *testing.T) {
	s := NewHello(testRepository{})
	out, err := s.Greet(t.Context(), dto.GreetInput{Name: "  "})
	if err != nil || out.Message != "欢迎，访客。" || out.Lang != "zh" || out.Name != "访客" {
		t.Fatal(out, err)
	}
	if _, err = s.Greet(t.Context(), dto.GreetInput{Lang: "en"}); !errors.Is(err, ErrTemplateNotFound) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = s.Greet(ctx, dto.GreetInput{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
