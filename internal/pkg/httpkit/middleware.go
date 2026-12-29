package httpkit

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"runtime/debug"
	"slices"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/pkg/errcode"
	"gozen.com/framework/internal/pkg/requestid"
	"gozen.com/framework/internal/pkg/response"
)

func RequestID() gin.HandlerFunc {
	valid := regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
	return func(c *gin.Context) {
		id := c.GetHeader("X-Request-ID")
		if !valid.MatchString(id) {
			id = uuid.NewString()
		}
		c.Request = c.Request.WithContext(requestid.With(c.Request.Context(), id))
		c.Header("X-Request-ID", id)
		c.Next()
	}
}

func AccessLog(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		ctx := c.Request.Context()
		log.InfoContext(ctx, "access", "request_id", requestid.From(ctx), "method", c.Request.Method, "path", c.Request.URL.Path, "route", c.FullPath(),
			"status", c.Writer.Status(), "latency", time.Since(start), "client_ip", c.ClientIP())
	}
}

func Recovery(log *slog.Logger, w *response.Writer) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if p := recover(); p != nil {
				c.Abort()
				ctx := c.Request.Context()
				log.ErrorContext(ctx, "panic", "request_id", requestid.From(ctx), "route", c.FullPath(), "panic", p, "stack", string(debug.Stack()))
				if !c.Writer.Written() {
					w.Fail(c, errcode.New(errcode.Internal, nil), nil)
				}
			}
		}()
		c.Next()
	}
}

func CORS(cfg config.CORS) gin.HandlerFunc {
	allow, expose := "Content-Type, Authorization, X-Request-ID", "X-Request-ID"
	if cfg.Idempotency {
		allow += ", Idempotency-Key"
	}
	if cfg.RateLimit {
		expose += ", Retry-After"
	}
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		c.Writer.Header().Add("Vary", "Origin")
		if origin == "" || (!slices.Contains(cfg.Origins, origin) && !slices.Contains(cfg.Origins, "*")) {
			return
		}
		c.Header("Access-Control-Allow-Origin", origin)
		c.Header("Access-Control-Expose-Headers", expose)
		if cfg.Credentials {
			c.Header("Access-Control-Allow-Credentials", "true")
		}
		if c.Request.Method == http.MethodOptions && c.GetHeader("Access-Control-Request-Method") != "" {
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			c.Header("Access-Control-Allow-Headers", allow)
			c.AbortWithStatus(http.StatusNoContent)
		}
	}
}

// Limits 通过请求上下文通知下游取消，保持响应写入在同一协程中执行。
func Limits(cfg config.Server, w *response.Writer) gin.HandlerFunc {
	return func(c *gin.Context) {
		if cfg.MaxBodyBytes > 0 {
			if c.Request.ContentLength > cfg.MaxBodyBytes {
				w.Fail(c, errcode.New(errcode.BodyTooLarge, nil), nil)
				return
			}
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, cfg.MaxBodyBytes)
		}
		if cfg.RequestTimeout <= 0 {
			c.Next()
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), cfg.RequestTimeout)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
		if ctx.Err() == context.DeadlineExceeded && !c.Writer.Written() {
			w.Fail(c, ctx.Err(), nil)
		}
	}
}
