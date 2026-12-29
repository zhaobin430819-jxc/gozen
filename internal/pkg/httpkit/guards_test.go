package httpkit

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/apistate"
)

func TestSessionLifecycle(t *testing.T) {
	r, h, logs := setup(t, config.CORS{})
	s := NewSessions(apistate.NewMemory(10), config.Session{TTL: time.Minute, Secure: true}, "demo:", "test_session", "/api")
	api := r.Group("/api", s.Middleware(h.Writer))
	api.POST("/login", func(c *gin.Context) {
		if err := s.Issue(c, "account-1"); err != nil {
			h.Fail(c, err, nil)
			return
		}
		h.Success(c, nil)
	})
	api.POST("/logout", func(c *gin.Context) {
		if err := s.Revoke(c); err != nil {
			h.Fail(c, err, nil)
			return
		}
		h.Success(c, nil)
	})
	api.POST("/me", func(c *gin.Context) { h.Success(c, Subject(c.Request.Context())) })
	call := func(path string, status int, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/"+path, nil)
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatal(path, w.Code, w.Body)
		}
		return w
	}
	if w := call("me", 200); w.Header().Get("Set-Cookie") != "" {
		t.Fatal("匿名请求自动签发了会话")
	}
	first := call("login", 200).Result().Cookies()[0]
	if !first.HttpOnly || !first.Secure || first.SameSite != http.SameSiteLaxMode || first.Path != "/api" || first.MaxAge != 60 || first.Domain != "" {
		t.Fatal("会话属性错误")
	}
	if !strings.Contains(call("me", 200, first).Body.String(), "account-1") {
		t.Fatal("会话身份未传递")
	}
	call("me", 401, first, first)
	call("me", 401, &http.Cookie{Name: first.Name, Value: "bad"})
	second := call("login", 200, first).Result().Cookies()[0]
	if second.Value == first.Value {
		t.Fatal("未更换凭据")
	}
	// 浏览器先接收新会话，再接收携带旧凭据的延迟请求响应。
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse("https://example.test/api/me")
	if err != nil {
		t.Fatal(err)
	}
	jar.SetCookies(u, []*http.Cookie{second})
	delayed := call("me", 401, first)
	jar.SetCookies(u, delayed.Result().Cookies())
	if got := jar.Cookies(u); len(got) != 1 || got[0].Value != second.Value {
		t.Error("旧请求的 401 清除了新会话")
	} else {
		call("me", 200, got[0])
	}
	if call("logout", 200, second).Result().Cookies()[0].MaxAge != -1 {
		t.Fatal("未删除 Cookie")
	}
	call("me", 401, second)
	if strings.Contains(logs.String(), first.Value) || strings.Contains(logs.String(), second.Value) {
		t.Fatal("日志泄漏凭据")
	}
}

type unavailable struct{ *apistate.Memory }

func (unavailable) Get(context.Context, string) ([]byte, error) {
	return nil, errors.New("private-backend")
}

func TestAPIFailures(t *testing.T) {
	r, h, logs := setup(t, config.CORS{})
	store := apistate.NewMemory(10)
	s := NewSessions(unavailable{store}, config.Session{TTL: time.Minute}, "demo:", "session", "/")
	r.GET("/session", s.Middleware(h.Writer), func(c *gin.Context) { t.Error("错误时放行") })
	req := httptest.NewRequest("GET", "/session", nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: strings.Repeat("A", 26)})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 503 || w.Header().Get("Set-Cookie") != "" || strings.Contains(w.Body.String()+logs.String(), "private-backend") {
		t.Fatal(w.Code, w.Body)
	}
	group := r.Group("/api", Idempotency(store, config.Idempotency{Enabled: true, TTL: time.Minute}, "demo:", h.Writer, slog.Default()))
	group.POST("/panic", func(c *gin.Context) { panic("异常") })
	group.POST("/failure", func(c *gin.Context) { h.Fail(c, errors.New("业务失败"), nil) })
	for _, path := range []string{"/api/panic", "/api/failure"} {
		for _, status := range []int{500, 409} {
			req := httptest.NewRequest("POST", path, nil)
			req.Header.Set("Idempotency-Key", "private-key")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != status || strings.Contains(logs.String(), "private-key") {
				t.Fatal(path, w.Code)
			}
		}
	}
}

// Gin 的 Status 允许外层中间件在真正写出之前改写状态。
func TestIdempotencyFinalStatus(t *testing.T) {
	r, h, _ := setup(t, config.CORS{})
	cfg := config.Idempotency{Enabled: true, RequireKey: true, TTL: time.Minute}
	guard := Idempotency(apistate.NewMemory(10), cfg, "review:", h.Writer, slog.Default())
	finalize := func(c *gin.Context) {
		c.Next()
		if len(c.Errors) > 0 && !c.Writer.Written() {
			h.Fail(c, c.Errors.Last().Err, nil)
		}
	}
	calls := 0
	r.POST("/write", finalize, guard, func(c *gin.Context) {
		calls++
		c.Status(http.StatusBadRequest)
		_ = c.Error(errors.New("业务处理错误"))
	})
	for _, want := range []int{500, 409} {
		req := httptest.NewRequest("POST", "/write", nil)
		req.Header.Set("Idempotency-Key", "same")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("期望 %d，实际 %d", want, w.Code)
		}
	}
	if calls != 1 {
		t.Errorf("处理器执行了 %d 次", calls)
	}
}
