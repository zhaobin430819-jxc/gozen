package logger

import (
	"context"
	"fmt"
	"go.opentelemetry.io/otel/trace"
	"gozen.com/framework/internal/pkg/requestid"
	"io"
	"log/slog"
	"strings"

	"gozen.com/framework/internal/config"
)

// New 创建会对配置密钥脱敏的日志器，底层错误中的密钥也会被遮盖。
func New(cfg config.Log, out io.Writer, secrets ...string) *slog.Logger {
	return NewWithLevel(cfg, out, new(slog.LevelVar), secrets...)
}

// NewWithLevel 让同一应用派生的日志器共享级别开关。
func NewWithLevel(cfg config.Log, out io.Writer, level *slog.LevelVar, secrets ...string) *slog.Logger {
	// 配置加载时已校验日志级别。
	_ = level.UnmarshalText([]byte(cfg.Level))
	opts := &slog.HandlerOptions{Level: level, ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Value.Kind() != slog.KindString && a.Value.Kind() != slog.KindAny {
			return a
		}
		text := fmt.Sprint(a.Value.Any())
		for _, secret := range secrets {
			if secret != "" {
				text = strings.ReplaceAll(text, secret, "[REDACTED]")
			}
		}
		return slog.String(a.Key, text)
	}}
	if cfg.Format == "json" {
		return slog.New(contextHandler{slog.NewJSONHandler(out, opts)})
	}
	return slog.New(contextHandler{slog.NewTextHandler(out, opts)})
}

type contextHandler struct{ slog.Handler }

func (h contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return contextHandler{h.Handler.WithAttrs(attrs)}
}
func (h contextHandler) WithGroup(group string) slog.Handler {
	return contextHandler{h.Handler.WithGroup(group)}
}

// Handle 自动关联请求和追踪标识，兼容已经显式附带请求标识的日志。
func (h contextHandler) Handle(ctx context.Context, r slog.Record) error {
	if id := requestid.From(ctx); id != "" {
		found := false
		r.Attrs(func(a slog.Attr) bool { found = a.Key == "request_id"; return !found })
		if !found {
			r.AddAttrs(slog.String("request_id", id))
		}
	}
	if span := trace.SpanContextFromContext(ctx); span.IsValid() {
		r.AddAttrs(slog.String("trace_id", span.TraceID().String()), slog.String("span_id", span.SpanID().String()))
	}
	return h.Handler.Handle(ctx, r)
}
