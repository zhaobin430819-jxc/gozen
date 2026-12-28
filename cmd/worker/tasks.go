package main

import (
	"context"
	"encoding/json"

	"gozen.com/framework/internal/module/hello"
	"gozen.com/framework/internal/module/hello/dto"
	"gozen.com/framework/internal/worker"
)

// 业务依赖在入口组装。处理器应响应取消，并按任务 ID 保证外部副作用幂等。
func tasks() map[string]worker.Handler {
	greetings := hello.New()
	return map[string]worker.Handler{
		"hello": func(ctx context.Context, t worker.Task) error {
			var input dto.GreetInput
			if err := json.Unmarshal(t.Payload, &input); err != nil {
				return err
			}
			_, err := greetings.Greet(ctx, input)
			return err
		},
	}
}
