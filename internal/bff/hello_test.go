package bff_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	approuter "gozen.com/framework/internal/bff/app_bff/router"
	webrouter "gozen.com/framework/internal/bff/web_bff/router"
	"gozen.com/framework/internal/bootstrap"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/clock"
	"gozen.com/framework/internal/module/hello/model"
	hello "gozen.com/framework/internal/module/hello/service"
	"gozen.com/framework/internal/pkg/httpkit"
	"gozen.com/framework/internal/pkg/requestid"
	"gozen.com/framework/internal/pkg/response"
	"gozen.com/framework/internal/pkg/validator"
)

type routerFactory func(*bootstrap.Dependencies) *gin.Engine

// 通过真实路由、绑定器和共享服务验证两端的请求与响应契约。
func TestHelloEndpoints(t *testing.T) {
	for _, tc := range []struct {
		label                      string
		router                     routerFactory
		prefix, method, path, body string
		status, code               int
		data                       map[string]any
		invalid                    string
	}{
		{"网页默认值", webrouter.New, "/api/web/v1", "GET", "/api/web/v1/hello", "", 200, 0, map[string]any{"name": "世界", "lang": "zh", "message": "你好，世界！"}, ""},
		{"自定义前缀", webrouter.New, "/custom", "GET", "/custom/hello?name=+Ada+&lang=en", "", 200, 0, map[string]any{"name": "Ada", "lang": "en", "message": "Hello, Ada!"}, ""},
		{"移动端精简视图", approuter.New, "/api/app/v1", "POST", "/api/app/v1/hello", `{"name":"小明"}`, 200, 0, map[string]any{"message": "你好，小明！"}, ""},
		{"网页语言校验", webrouter.New, "/api/web/v1", "GET", "/api/web/v1/hello?lang=fr", "", 400, 40000, nil, "lang"},
		{"移动端姓名长度", approuter.New, "/api/app/v1", "POST", "/api/app/v1/hello", `{"name":"` + strings.Repeat("张", 65) + `"}`, 400, 40000, nil, "name"},
		{"移动端格式错误", approuter.New, "/api/app/v1", "POST", "/api/app/v1/hello", `{`, 400, 40000, nil, "_"},
		{"隔离移动端路由", webrouter.New, "/api/web/v1", "POST", "/api/app/v1/hello", `{}`, 404, 40400, nil, ""},
		{"隔离网页路由", approuter.New, "/api/app/v1", "GET", "/api/web/v1/hello", "", 404, 40400, nil, ""},
		{"不允许的请求方法", approuter.New, "/api/app/v1", "GET", "/api/app/v1/hello", "", 405, 40500, nil, ""},
	} {
		t.Run(tc.label, func(t *testing.T) {
			w := callHello(t, tc.router, tc.prefix, tc.method, tc.path, tc.body)
			var got struct {
				Code      int
				Msg       string
				Data      map[string]any
				Timestamp int64
			}
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if w.Code != tc.status || got.Code != tc.code || got.Timestamp <= 0 {
				t.Fatal(w.Code, w.Body)
			}
			if tc.invalid != "" {
				fields, ok := got.Data["fields"].(map[string]any)
				if !ok || fields[tc.invalid] == nil || got.Msg != "参数校验失败" {
					t.Fatal(w.Body)
				}
			} else if !reflect.DeepEqual(got.Data, tc.data) {
				t.Fatal(w.Body)
			}
			t.Log(w.Body.String())
		})
	}
}

func helloRouter(t *testing.T, router routerFactory, prefix string) http.Handler {
	t.Helper()
	v, err := validator.New()
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := httpkit.NewHandler(response.New(clock.New(), log), v, func(context.Context) error { return nil })
	server := config.Server{Prefix: prefix}
	return router(&bootstrap.Dependencies{Server: server, Logger: log, HTTP: h})
}

func callHello(t *testing.T, router routerFactory, prefix, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := helloRouter(t, router, prefix)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-Request-ID", "hello-test")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// 并发复用同一个路由和翻译器，检查不同请求的语言不会互相影响。
func TestHelloLocalizedValidation(t *testing.T) {
	web := helloRouter(t, webrouter.New, "/v1")
	app := helloRouter(t, approuter.New, "/v1")
	const form = "application/x-www-form-urlencoded"
	var parts strings.Builder
	m := multipart.NewWriter(&parts)
	if err := m.WriteField("name", ""); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		label                                                          string
		router                                                         http.Handler
		method, path, contentType, body, accept, language, field, want string
	}{
		{"默认中文查询", web, "GET", "/v1/hello?lang=fr", "", "", "", "zh", "lang", "问候语言只支持 zh 或 en"},
		{"英文查询", web, "GET", "/v1/hello?lang=fr", "", "", "zh-CN;q=0.3,en-US;q=0.9", "en", "lang", "Greeting language must be zh or en"},
		{"中文路径", web, "POST", "/v1/hello/fr", form, "name=Ada", "zh-Hans", "zh", "lang", "路径中的语言只支持 zh 或 en"},
		{"英文路径", web, "POST", "/v1/hello/fr", form, "", "fr,en-GB;q=0.5", "en", "lang", "Path language must be zh or en"},
		{"查询参数不能代替表单", web, "POST", "/v1/hello/en?name=Ada", form, "", "de", "zh", "name", "请填写姓名"},
		{"英文表单必填", web, "POST", "/v1/hello/zh", form, "name=", "en", "en", "name", "Please enter your name"},
		{"英文表单长度", web, "POST", "/v1/hello/zh", form, "name=" + strings.Repeat("a", 65), "en", "en", "name", "Name must not exceed 64 characters"},
		{"分段表单", web, "POST", "/v1/hello/en", m.FormDataContentType(), parts.String(), "zh-CN", "zh", "name", "请填写姓名"},
		{"中文请求体", app, "POST", "/v1/hello", "application/json", `{"name":"` + strings.Repeat("张", 65) + `","lang":"en"}`, "en;q=0", "zh", "name", "姓名不能超过 64 个字符"},
		{"英文请求体", app, "POST", "/v1/hello", "application/json", `{"lang":"fr"}`, "en", "en", "lang", "Greeting language must be zh or en"},
		{"格式错误", app, "POST", "/v1/hello", "application/json", `{`, "en", "en", "_", "Invalid request format"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Accept-Language", tc.accept)
			req.Header.Set("Content-Type", tc.contentType)
			w := httptest.NewRecorder()
			tc.router.ServeHTTP(w, req)
			var got struct {
				Code int
				Msg  string
				Data map[string]map[string]string
			}
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			title := "参数校验失败"
			if tc.language == "en" {
				title = "Parameter validation failed"
			}
			if w.Code != 400 || got.Code != 40000 || got.Msg != title || len(got.Data) != 1 || got.Data["fields"][tc.field] != tc.want || w.Header().Get("Content-Language") != tc.language {
				t.Fatal(w.Code, w.Header(), w.Body)
			}
			t.Log(w.Body.String())
		})
	}
}

func TestHelloFormSuccess(t *testing.T) {
	r := helloRouter(t, webrouter.New, "/v1")
	req := httptest.NewRequest("POST", "/v1/hello/en", strings.NewReader("name=Ada"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept-Language", "zh-CN")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Hello, Ada!") {
		t.Fatal(w.Code, w.Body)
	}
}

// 模拟查询异常，同时检查请求标识是否传到仓储。
type testTemplates struct{ t *testing.T }

func (r testTemplates) FindByLang(ctx context.Context, lang string) (model.Template, bool, error) {
	if requestid.From(ctx) != "hello-test" {
		r.t.Fatal("仓储未收到请求标识")
	}
	if lang == "en" {
		return model.Template{}, false, errors.New("private SQL details")
	}
	return model.Template{}, false, nil
}

func TestHelloRepositoryErrors(t *testing.T) {
	greetings := hello.NewHello(testTemplates{t})
	withRepository := func(register func(*gin.RouterGroup, *httpkit.Handler, hello.Hello)) routerFactory {
		return func(deps *bootstrap.Dependencies) *gin.Engine {
			r := httpkit.NewRouter(deps.Logger, deps.HTTP, deps.CORS)
			register(r.Group(deps.Server.Prefix), deps.HTTP, greetings)
			return r
		}
	}
	web := withRepository(webrouter.RegisterHello)
	app := withRepository(approuter.RegisterHello)
	for _, call := range []struct {
		router             routerFactory
		method, path, body string
		status, code       int
	}{
		{web, "GET", "/v1/hello", "", 404, 40401},
		{app, "POST", "/v1/hello", `{}`, 404, 40401},
		{web, "GET", "/v1/hello?lang=en", "", 500, 50000},
		{app, "POST", "/v1/hello", `{"lang":"en"}`, 500, 50000},
	} {
		w := callHello(t, call.router, "/v1", call.method, call.path, call.body)
		var got response.Body
		if json.Unmarshal(w.Body.Bytes(), &got) != nil || w.Code != call.status || int(got.Code) != call.code || got.Data != nil || strings.Contains(w.Body.String(), "private SQL") {
			t.Fatal(w.Code, w.Body)
		}
	}
}

func TestBusinessMiddlewareScope(t *testing.T) {
	r := helloRouter(t, func(deps *bootstrap.Dependencies) *gin.Engine {
		deps.API = []gin.HandlerFunc{func(c *gin.Context) { c.AbortWithStatus(http.StatusForbidden) }}
		return webrouter.New(deps)
	}, "/api")
	for path, status := range map[string]int{"/api/hello": 403, "/readyz": 200, "/healthz": 200} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != status {
			t.Fatal(path, w.Code)
		}
	}
}
