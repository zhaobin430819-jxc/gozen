package hello

import (
	"gozen.com/framework/internal/module/hello/repository"
	"gozen.com/framework/internal/module/hello/service"
)

// New 使用内置模板，其他仓储可通过 service.NewHello 注入。
func New() service.Hello {
	return service.NewHello(repository.NewBuiltin())
}
