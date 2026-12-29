package bootstrap

import (
	"log/slog"

	"github.com/gin-gonic/gin"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/pkg/httpkit"
)

// Dependencies 供路由组装时使用，资源由应用统一创建和关闭。
type Dependencies struct {
	Observers []gin.HandlerFunc
	// API 只作用于业务路由组，可注入认证、权限、限流或幂等中间件。
	API       []gin.HandlerFunc
	Sessions  *httpkit.Sessions
	Server    config.Server
	CORS      config.CORS
	Resources *Resources
	Logger    *slog.Logger
	HTTP      *httpkit.Handler
}
