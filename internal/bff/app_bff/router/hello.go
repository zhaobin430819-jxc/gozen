package router

import (
	"github.com/gin-gonic/gin"
	"gozen.com/framework/internal/bff/app_bff/dto"
	"gozen.com/framework/internal/bff/app_bff/handler"
	"gozen.com/framework/internal/bff/app_bff/service"
	hello "gozen.com/framework/internal/module/hello/service"
	"gozen.com/framework/internal/pkg/httpkit"
	"gozen.com/framework/internal/pkg/openapi"
)

// RegisterHello 组装本端的问候服务和处理器，并注册接口。
func RegisterHello(api *gin.RouterGroup, h *httpkit.Handler, greetings hello.Hello) {
	view := service.NewHello(greetings)
	greeting := handler.NewHello(view, h.Validator, h.Writer)
	errors := map[int]string{400: "参数校验失败（40000）", 404: "模板不存在（40401）", 413: "请求体过大（41300）", 500: "内部错误（50000）", 504: "请求超时（50400）"}
	h.Docs.Handle(api, "POST", "/hello", greeting.Greet, openapi.Operation{Group: "问候", Summary: "获取问候语", JSON: dto.HelloRequest{}, Response: dto.HelloResponse{}, Errors: errors})

}
