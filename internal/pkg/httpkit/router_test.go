package httpkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/pkg/errcode"
	"gozen.com/framework/internal/pkg/requestid"
	"gozen.com/framework/internal/pkg/response"
	"gozen.com/framework/internal/pkg/validator"
)

type fixedClock struct{}

func (fixedClock) UnixMilli() int64 { return 1234567890123 }

func setup(t *testing.T, cors config.CORS) (*gin.Engine, *Handler, *bytes.Buffer) {
	t.Helper()
	buf := new(bytes.Buffer)
	log := slog.New(slog.NewJSONHandler(buf, nil))
	v, err := validator.New()
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(response.New(fixedClock{}, log), v, func(context.Context) error { return errors.New("db down") })
	return NewRouter(log, h, cors), h, buf
}

func request(r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-Request-ID", "test-42")
	req.Header.Set("Authorization", "Bearer private-token")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestResponses(t *testing.T) {
	r, h, logs := setup(t, config.CORS{})
	cause := errors.New("sensitive SQL")
	wrapped := fmt.Errorf("outer: %w", errcode.New(errcode.NotFound, cause))
	var appErr *errcode.AppError
	if !errors.Is(wrapped, cause) || !errors.As(wrapped, &appErr) {
		t.Fatal("lost cause")
	}
	r.GET("/wrapped", func(c *gin.Context) { h.Fail(c, wrapped, nil) })
	r.GET("/unknown", func(c *gin.Context) { h.Fail(c, cause, "private") })
	for _, tc := range []struct {
		method, path string
		status, code int
		msg          string
	}{
		{"GET", "/healthz", 200, 0, "success"}, {"GET", "/readyz", 503, 50300, "服务暂不可用"},
		{"POST", "/healthz", 405, 40500, "请求方法不允许"}, {"GET", "/no", 404, 40400, "接口不存在"},
		{"GET", "/wrapped", 404, 40400, "接口不存在"}, {"GET", "/unknown", 500, 50000, "服务器内部错误"},
	} {
		w := request(r, tc.method, tc.path, "")
		want := fmt.Sprintf(`{"code":%d,"msg":"%s","data":null,"timestamp":1234567890123}`, tc.code, tc.msg)
		if w.Code != tc.status || w.Body.String() != want || w.Header().Get("X-Request-ID") != "test-42" {
			t.Errorf("%s %s: %d %s", tc.method, tc.path, w.Code, w.Body)
		}
	}
	if !strings.Contains(logs.String(), cause.Error()) {
		t.Fatal("original error missing")
	}
}

func TestPanicAndRequestID(t *testing.T) {
	r, h, logs := setup(t, config.CORS{})
	r.GET("/panic", func(c *gin.Context) { panic("private panic") })
	r.GET("/flushed", func(c *gin.Context) { h.Success(c, 1); panic("too late") })
	r.GET("/id", func(c *gin.Context) { h.Success(c, requestid.From(c.Request.Context())) })
	w := request(r, "GET", "/panic?secret=hidden", "private-body")
	if w.Code != 500 || w.Body.String() != `{"code":50000,"msg":"服务器内部错误","data":null,"timestamp":1234567890123}` {
		t.Fatal(w.Code, w.Body)
	}
	for _, s := range []string{"private panic", "stack", `"status":500`, "test-42", `"route":"/panic"`} {
		if !strings.Contains(logs.String(), s) {
			t.Fatalf("missing %s", s)
		}
	}
	for _, s := range []string{"private-token", "private-body", "hidden"} {
		if strings.Contains(logs.String(), s) {
			t.Fatal("sensitive request logged")
		}
	}
	w = request(r, "GET", "/flushed", "")
	if w.Code != 200 || !json.Valid(w.Body.Bytes()) || strings.Contains(w.Body.String(), "50000") {
		t.Fatal(w.Body)
	}
	req := httptest.NewRequest("GET", "/id", nil)
	req.Header.Set("X-Request-ID", "invalid id")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	id := w.Header().Get("X-Request-ID")
	if uuid.Validate(id) != nil || !strings.Contains(w.Body.String(), id) {
		t.Fatal(w.Header(), w.Body)
	}
}

func TestChineseValidation(t *testing.T) {
	type input struct {
		Required string `json:"display_name,omitempty" form:"name" validate:"required"`
		Min      string `json:"short" validate:"min=3"`
		Max      string `json:"long" form:"long" validate:"max=2"`
		Email    string `json:"mail" validate:"email"`
		Type     string `json:"type" validate:"oneof=a b"`
	}
	r, h, _ := setup(t, config.CORS{})
	bind := func(c *gin.Context) {
		var dst input
		fn := h.Validator.JSON
		if c.Request.Method == "GET" {
			fn = h.Validator.Query
		}
		if bad := fn(c, &dst); bad != nil {
			h.Fail(c, errcode.New(errcode.InvalidParams, nil), bad)
			return
		}
		h.Success(c, nil)
	}
	r.POST("/", bind)
	r.GET("/", bind)
	for _, method := range []string{"POST", "GET"} {
		w := request(r, method, "/?long=abc", `{"long":"abc"}`)
		var body struct {
			Code int
			Msg  string
			Data validator.Failure
		}
		if json.Unmarshal(w.Body.Bytes(), &body) != nil || w.Code != 400 || body.Msg != "参数校验失败" || body.Code != 40000 {
			t.Fatal(w.Code, w.Body)
		}
		for _, k := range []string{"display_name", "short", "long", "mail", "type"} {
			msg := body.Data.Fields[k]
			if !strings.Contains(msg, k) || strings.Contains(msg, "Error:") || strings.IndexFunc(msg, func(r rune) bool { return r > 127 }) < 0 {
				t.Errorf("%s %s: %s", method, k, w.Body)
			}
		}
	}
	if w := request(r, "POST", "/", `{`); w.Code != 400 || !strings.Contains(w.Body.String(), "请求参数格式错误") {
		t.Fatal(w.Body)
	}
	if w := request(r, "POST", "/", `{"display_name":"abc","short":"abc","mail":"a@example.org","type":"b"}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
}

func TestCORS(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		r, _, _ := setup(t, config.CORS{Enabled: enabled, Credentials: true, Origins: []string{"https://example.org"}})
		req := httptest.NewRequest("OPTIONS", "/healthz", nil)
		req.Header.Set("Origin", "https://example.org")
		req.Header.Set("Access-Control-Request-Method", "GET")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if (w.Code == 204) != enabled || (w.Header().Get("Access-Control-Allow-Origin") == "https://example.org") != enabled {
			t.Fatal(w.Code, w.Header())
		}
	}
}
