package router

import (
	"github.com/gin-gonic/gin"
	"gozen.com/framework/internal/bff/web_bff/dto"
	"gozen.com/framework/internal/bff/web_bff/handler"
	"gozen.com/framework/internal/bff/web_bff/service"
	hello "gozen.com/framework/internal/module/hello/service"
	"gozen.com/framework/internal/pkg/httpkit"
	"gozen.com/framework/internal/pkg/openapi"
)

// RegisterHello 组装本端的问候服务和处理器，并注册接口。
func RegisterHello(api *gin.RouterGroup, h *httpkit.Handler, greetings hello.Hello) {
	view := service.NewHello(greetings)
	greeting := handler.NewHello(view, h.Validator, h.Writer)
	errors := map[int]string{400: "参数校验失败（40000）", 404: "模板不存在（40401）", 413: "请求体过大（41300）", 500: "内部错误（50000）", 504: "请求超时（50400）"}
	h.Docs.Handle(api, "GET", "/hello", greeting.Greet, openapi.Operation{Group: "问候", Summary: "获取问候语", Query: dto.HelloRequest{}, Response: dto.HelloResponse{}, Errors: errors})
	h.Docs.Handle(api, "POST", "/hello/:lang", greeting.GreetForm, openapi.Operation{Group: "问候", Summary: "按语言提交表单", Path: dto.HelloPath{}, Form: dto.HelloForm{}, Response: dto.HelloResponse{}, Errors: errors})
}
