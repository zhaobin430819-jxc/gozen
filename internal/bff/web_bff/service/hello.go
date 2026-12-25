package service

import (
	"context"
	"gozen.com/framework/internal/bff/helloerror"

	"gozen.com/framework/internal/bff/web_bff/dto"
	module "gozen.com/framework/internal/module/hello/dto"
	hello "gozen.com/framework/internal/module/hello/service"
)

// Hello 只负责网页端的视图组装和模块错误映射。
type Hello struct{ greetings hello.Hello }

func NewHello(greetings hello.Hello) *Hello { return &Hello{greetings: greetings} }

func (s *Hello) Greet(ctx context.Context, in module.GreetInput) (dto.HelloResponse, error) {
	result, err := s.greetings.Greet(ctx, in)

	if err != nil {
		return dto.HelloResponse{}, helloerror.Map(err)
	}
	return dto.HelloResponse{Name: result.Name, Lang: result.Lang, Message: result.Message}, nil
}
