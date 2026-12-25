package response

import (
	"context"
	"errors"
	"gozen.com/framework/internal/pkg/i18n"
	"log/slog"

	"github.com/gin-gonic/gin"
	"gozen.com/framework/internal/pkg/clock"
	"gozen.com/framework/internal/pkg/errcode"
	"gozen.com/framework/internal/pkg/requestid"
	"gozen.com/framework/internal/pkg/validator"
)

type Body struct {
	Code      errcode.Code `json:"code"`
	Msg       string       `json:"msg"`
	Data      any          `json:"data"`
	Timestamp int64        `json:"timestamp"`
}

type Writer struct {
	clock clock.Clock
	log   *slog.Logger
}

func New(clk clock.Clock, log *slog.Logger) *Writer { return &Writer{clk, log} }

func (w *Writer) write(c *gin.Context, code errcode.Code, def errcode.Definition, data any) {
	if c.Writer.Written() {
		return
	}
	if errors.Is(c.Request.Context().Err(), context.DeadlineExceeded) {
		code, def, data = errcode.Timeout, errcode.Timeout.Definition(), nil
	}
	if code != errcode.OK {
		lang := i18n.Locale(c.GetHeader("Accept-Language"))
		c.Writer.Header().Add("Vary", "Accept-Language")
		c.Header("Content-Language", lang)
		if lang == "en" && def.EN != "" {
			def.Msg = def.EN
		}
	}
	c.JSON(def.HTTPStatus, Body{code, def.Msg, data, w.clock.UnixMilli()})
}

func (w *Writer) Success(c *gin.Context, data any) {
	w.write(c, errcode.OK, errcode.OK.Definition(), data)
}

func (w *Writer) InvalidParams(c *gin.Context, bad *validator.Failure) {
	if bad != nil && bad.TooLarge {
		w.Fail(c, errcode.New(errcode.BodyTooLarge, nil), nil)
		return
	}
	w.Fail(c, errcode.New(errcode.InvalidParams, nil), bad)
}

func (w *Writer) Fail(c *gin.Context, err error, data any) {
	if errors.Is(err, context.Canceled) && c.Request.Context().Err() == context.Canceled {
		c.Abort()
		return
	}
	var appErr *errcode.AppError
	if errors.As(err, &appErr) && appErr != nil && appErr.Code != errcode.OK && appErr.Definition().HTTPStatus < 500 {
		c.Abort()
		w.write(c, appErr.Code, appErr.Definition(), data)
		return
	}
	code := errcode.Internal
	if appErr != nil && appErr.Code == errcode.Unavailable {
		code = errcode.Unavailable
	} else if errors.Is(err, context.DeadlineExceeded) || (appErr != nil && appErr.Code == errcode.Timeout) {
		code = errcode.Timeout
	} else if appErr == nil || appErr.Code != errcode.Internal || appErr.Unwrap() != nil {
		ctx := c.Request.Context()
		err = errcode.Wrap(err, "request failed")
		w.log.ErrorContext(ctx, "request failed", "request_id", requestid.From(ctx), "error", err, "stack", errcode.Stack(err))
	}
	c.Abort()
	w.write(c, code, code.Definition(), nil)
}
