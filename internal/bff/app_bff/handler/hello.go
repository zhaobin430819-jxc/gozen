package handler

import (
	"github.com/gin-gonic/gin"
	"gozen.com/framework/internal/bff/app_bff/dto"
	"gozen.com/framework/internal/bff/app_bff/service"
	module "gozen.com/framework/internal/module/hello/dto"
	"gozen.com/framework/internal/pkg/response"
	"gozen.com/framework/internal/pkg/validator"
)

type Hello struct {
	service   *service.Hello
	validator *validator.Validator
	writer    *response.Writer
}

func NewHello(s *service.Hello, v *validator.Validator, w *response.Writer) *Hello {
	return &Hello{service: s, validator: v, writer: w}
}

// Greet 绑定移动端请求，沿用请求上下文调用服务。
func (h *Hello) Greet(c *gin.Context) {
	var req dto.HelloRequest
	if bad := h.validator.JSON(c, &req); bad != nil {
		h.writer.InvalidParams(c, bad)
		return
	}
	out, err := h.service.Greet(c.Request.Context(), module.GreetInput{Name: req.Name, Lang: req.Lang})
	if err != nil {
		h.writer.Fail(c, err, nil)
		return
	}
	h.writer.Success(c, out)
}
