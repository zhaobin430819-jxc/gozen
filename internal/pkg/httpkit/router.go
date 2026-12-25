package httpkit

import (
	"context"
	"log/slog"

	"github.com/gin-gonic/gin"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/pkg/errcode"
	"gozen.com/framework/internal/pkg/openapi"
	"gozen.com/framework/internal/pkg/response"
	"gozen.com/framework/internal/pkg/validator"
)

type Handler struct {
	*response.Writer
	Validator *validator.Validator
	Docs      *openapi.Document
	ready     func(context.Context) error
}

func NewHandler(w *response.Writer, v *validator.Validator, ready func(context.Context) error) *Handler {
	return &Handler{Writer: w, Validator: v, ready: ready}
}

func (h *Handler) Health(c *gin.Context) { h.Success(c, nil) }

func (h *Handler) Ready(c *gin.Context) {
	if err := h.ready(c.Request.Context()); err != nil {
		h.Fail(c, errcode.New(errcode.Unavailable, err), nil)
		return
	}
	h.Success(c, nil)
}

func (h *Handler) NoRoute(c *gin.Context) { h.Fail(c, errcode.New(errcode.NotFound, nil), nil) }

func (h *Handler) NoMethod(c *gin.Context) {
	h.Fail(c, errcode.New(errcode.MethodNotAllowed, nil), nil)
}

func NewRouter(log *slog.Logger, h *Handler, cors config.CORS, observers ...gin.HandlerFunc) *gin.Engine {
	r := gin.New()
	r.HandleMethodNotAllowed = true
	r.RedirectTrailingSlash = false
	_ = r.SetTrustedProxies(nil)
	r.Use(RequestID())
	r.Use(observers...)
	r.Use(AccessLog(log), Recovery(log, h.Writer))
	if cors.Enabled {
		r.Use(CORS(cors))
	}
	r.NoRoute(h.NoRoute)
	r.NoMethod(h.NoMethod)
	r.GET("/healthz", h.Health)
	r.GET("/readyz", h.Ready)
	return r
}
