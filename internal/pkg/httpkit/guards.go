package httpkit

import (
	"context"
	"crypto/rand"
	"log/slog"
	"regexp"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/pkg/errcode"
	"gozen.com/framework/internal/pkg/i18n"
	"gozen.com/framework/internal/pkg/requestid"
	"gozen.com/framework/internal/pkg/response"
	"gozen.com/framework/internal/pkg/validator"
)

type Counter interface {
	Take(context.Context, string, int, time.Duration) (time.Duration, error)
}

func RateLimit(store Counter, cfg config.RateLimit, prefix string, w *response.Writer) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := prefix + "rate:" + digest(c.Request.Method+"\x00"+c.FullPath()+"\x00"+c.ClientIP())
		wait, err := store.Take(c.Request.Context(), key, cfg.Limit, cfg.Window)
		if err != nil {
			w.Fail(c, errcode.New(errcode.Unavailable, err), nil)
			return
		}
		if wait > 0 {
			c.Header("Retry-After", strconv.FormatInt(int64((wait-1)/time.Second)+1, 10))
			w.Fail(c, errcode.New(errcode.TooManyRequests, nil), nil)
		}
	}
}

var idempotencyKey = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,127}$`)

type pendingRelease struct{}

// FinalizeIdempotency 等自定义中间件完成错误映射后，再检查尚未写出的响应。
func FinalizeIdempotency(c *gin.Context) {
	c.Next()
	if status := c.Writer.Status(); c.Writer.Written() && status >= 400 && status < 500 {
		if release, ok := c.Get(pendingRelease{}); ok {
			release.(func())()
		}
	}
}

// Idempotency 只阻止重复执行，不保存或重放业务响应。
func Idempotency(store Records, cfg config.Idempotency, prefix string, w *response.Writer, log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !cfg.Applies(c.Request.Method) {
			return
		}
		keys := c.Request.Header.Values("Idempotency-Key")
		if len(keys) == 0 && !cfg.RequireKey {
			return
		}
		if len(keys) != 1 || !idempotencyKey.MatchString(keys[0]) {
			msg := "请提供单个有效的幂等键"
			if i18n.Locale(c.GetHeader("Accept-Language")) == "en" {
				msg = "Provide one valid idempotency key"
			}
			w.InvalidParams(c, &validator.Failure{Fields: map[string]string{"Idempotency-Key": msg}})
			return
		}
		ctx := c.Request.Context()
		scope := "ip:" + c.ClientIP()
		if subject := Subject(ctx); subject != "" {
			scope = "subject:" + subject
		}
		key := prefix + "idem:" + digest(c.Request.Method+"\x00"+c.FullPath()+"\x00"+scope+"\x00"+keys[0])
		owner := []byte(rand.Text())
		ok, err := store.SetIfAbsent(ctx, key, owner, cfg.TTL)
		if err != nil {
			w.Fail(c, errcode.New(errcode.Unavailable, err), nil)
			return
		}
		if !ok {
			w.Fail(c, errcode.New(errcode.Duplicate, nil), nil)
			return
		}
		c.Next()
		if c.Writer.Written() && (c.Writer.Status() < 400 || c.Writer.Status() >= 500) {
			return
		}
		release := func() {
			if err := store.DeleteIfEqual(ctx, key, owner); err != nil {
				log.WarnContext(ctx, "幂等键释放失败，将保留至过期", "request_id", requestid.From(ctx), "route", c.FullPath())
			}
		}
		// Gin 的 Status 只是预设值，外层中间件仍可改写。无法确认最终结果时保留占用。
		if !c.Writer.Written() {
			c.Set(pendingRelease{}, release)
			return
		}
		release()
	}
}
