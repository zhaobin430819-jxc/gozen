package handler

import (
	"github.com/gin-gonic/gin"
	"gozen.com/framework/internal/bff/web_bff/dto"
	"gozen.com/framework/internal/bff/web_bff/service"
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

// Greet 绑定网页端请求，沿用请求上下文调用服务。
func (h *Hello) Greet(c *gin.Context) {
	var req dto.HelloRequest
	if bad := h.validator.Query(c, &req); bad != nil {
		h.writer.InvalidParams(c, bad)
		return
	}
	h.greet(c, module.GreetInput{Name: req.Name, Lang: req.Lang})
}

// GreetForm 先校验路径参数，再读取表单，任一失败都不会调用服务。
func (h *Hello) GreetForm(c *gin.Context) {
	var path dto.HelloPath
	if bad := h.validator.Path(c, &path); bad != nil {
		h.writer.InvalidParams(c, bad)
		return
	}
	var form dto.HelloForm
	if bad := h.validator.Form(c, &form); bad != nil {
		h.writer.InvalidParams(c, bad)
		return
	}
	h.greet(c, module.GreetInput{Name: form.Name, Lang: path.Lang})
}

func (h *Hello) greet(c *gin.Context, in module.GreetInput) {
	out, err := h.service.Greet(c.Request.Context(), in)
	if err != nil {
		h.writer.Fail(c, err, nil)
		return
	}
	h.writer.Success(c, out)
}
