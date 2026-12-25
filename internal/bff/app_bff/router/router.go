package router

import (
	"github.com/gin-gonic/gin"
	"gozen.com/framework/internal/bootstrap"
	"gozen.com/framework/internal/module/hello"
	"gozen.com/framework/internal/pkg/httpkit"
)

func New(deps *bootstrap.Dependencies) *gin.Engine {
	r := httpkit.NewRouter(deps.Logger, deps.HTTP, deps.CORS, deps.Observers...)
	api := r.Group(deps.Server.Prefix)
	api.Use(httpkit.Limits(deps.Server, deps.HTTP.Writer))
	api.Use(deps.API...)
	RegisterHello(api, deps.HTTP, hello.New())
	return r
}
