//go:build integration

package integration

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gozen.com/framework/internal/bootstrap"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/clock"
	"gozen.com/framework/internal/pkg/httpkit"
	"gozen.com/framework/internal/pkg/response"
)

// 两个实例借用各自的命名连接池，验证状态共享、真实路由隔离和原子占用。
func TestAPIStateRedis(t *testing.T) {
	addr := os.Getenv("INTEGRATION_REDIS_ADDR")
	if addr == "" {
		t.Fatal("需要隔离的 INTEGRATION_REDIS_ADDR")
	}
	namespace := uuid.NewString()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	var writes atomic.Int32
	setup := func(name, env string, offline bool) *gin.Engine {
		t.Helper()
		server := config.Redis{Enabled: true, Addr: addr, PoolSize: 8, Timeout: time.Second,
			Password: os.Getenv("INTEGRATION_REDIS_PASSWORD"), Username: os.Getenv("INTEGRATION_REDIS_USERNAME")}
		if offline {
			server.Addr = address(t)
			server.Required = new(false)
			server.Timeout = 100 * time.Millisecond
		}
		cfg := config.Config{Env: env, RedisInstances: map[string]config.Redis{"guard": server},
			Server: config.Server{Prefix: "/api"}, Cache: config.Cache{Driver: "memory", TTL: time.Minute},
			APIState:    config.APIState{Driver: "redis", Namespace: namespace, Instance: "guard"},
			Session:     config.Session{Enabled: true, TTL: time.Minute},
			RateLimit:   config.RateLimit{Enabled: true, Limit: 100, Window: time.Minute},
			Idempotency: config.Idempotency{Enabled: true, RequireKey: true, TTL: time.Minute}}
		r, err := bootstrap.Open(t.Context(), name, cfg, log)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := r.Close(); err != nil {
				t.Error(err)
			}
		})
		h := httpkit.NewHandler(response.New(clock.New(), log), nil, r.Check)
		d := &bootstrap.Dependencies{Logger: log, Resources: r, HTTP: h}
		// 业务处理器仅预设错误码，由外层完成实际写入。
		mapError := func(c *gin.Context) {
			c.Next()
			if !c.Writer.Written() && c.Writer.Status() == 400 {
				if c.Query("error") == "client" {
					c.AbortWithStatus(422)
				} else {
					c.AbortWithStatus(500)
				}
			}
		}
		if err = d.ConfigureAPI(name, cfg, []gin.HandlerFunc{mapError}); err != nil {
			t.Fatal(err)
		}
		engine := httpkit.NewRouter(log, h, config.CORS{})
		api := engine.Group("/api", d.API...)
		api.POST("/issue", func(c *gin.Context) {
			if err := d.Sessions.Issue(c, "demo"); err != nil {
				h.Fail(c, err, nil)
				return
			}
			h.Success(c, nil)
		})
		api.GET("/me", func(c *gin.Context) { h.Success(c, httpkit.Subject(c.Request.Context())) })
		api.POST("/logout", func(c *gin.Context) {
			if err := d.Sessions.Revoke(c); err != nil {
				h.Fail(c, err, nil)
				return
			}
			h.Success(c, nil)
		})
		api.POST("/mapped", func(c *gin.Context) {
			if c.Query("error") != "" {
				c.Status(400)
				return
			}
			h.Success(c, nil)
		})
		api.POST("/write", func(c *gin.Context) {
			if c.Query("invalid") != "" {
				h.InvalidParams(c, nil)
				return
			}
			writes.Add(1)
			h.Success(c, nil)
		})
		client, _ := r.Redis("guard")
		engine.GET("/limited", httpkit.RateLimit(client, config.RateLimit{Limit: 2, Window: time.Minute}, namespace, h.Writer), h.Health)
		return engine
	}
	one, two := setup("web_bff", "test", false), setup("web_bff", "test", false)
	app, stage := setup("app_bff", "test", false), setup("web_bff", "stage", false)
	call := func(engine *gin.Engine, method, path, key string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), method, path, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		return w
	}
	for _, tc := range []struct {
		key          string
		first, retry int
	}{{"server", 500, 409}, {"client", 422, 200}} {
		if w := call(one, "POST", "/api/mapped?error="+tc.key, tc.key, nil); w.Code != tc.first {
			t.Fatal(tc, w.Code)
		}
		if w := call(two, "POST", "/api/mapped", tc.key, nil); w.Code != tc.retry {
			t.Fatal(tc, w.Code)
		}
	}
	login := call(one, "POST", "/api/issue", "login", nil)
	if login.Code != 200 || len(login.Result().Cookies()) != 1 {
		t.Fatal(login.Code, login.Body)
	}
	cookie := login.Result().Cookies()[0]
	if w := call(two, "GET", "/api/me", "", cookie); w.Code != 200 || !strings.Contains(w.Body.String(), `"demo"`) {
		t.Fatal(w.Code, w.Body)
	}
	for _, other := range []struct {
		engine    *gin.Engine
		name, env string
	}{{app, "app_bff", "test"}, {stage, "web_bff", "stage"}} {
		engine := other.engine
		cfg := config.Config{Env: other.env, APIState: config.APIState{Namespace: namespace}}
		otherName := cfg.SessionCookieName(other.name)
		if otherName == cookie.Name {
			t.Fatal("不同端或环境共用会话名称")
		}
		if w := call(engine, "GET", "/api/me", "", &http.Cookie{Name: otherName, Value: cookie.Value}); w.Code != 401 {
			t.Fatal(other.name, other.env, w.Code)
		}
		if w := call(engine, "POST", "/api/write", "same", nil); w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
	}
	if w := call(one, "POST", "/api/write?invalid=1", "same", nil); w.Code != 400 {
		t.Fatal(w.Code, w.Body)
	}
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			w := call([]*gin.Engine{one, two}[i%2], "POST", "/api/write", "same", nil)
			if w.Code != 200 && w.Code != 409 {
				t.Error(w.Code, w.Body)
			}
		})
	}
	wg.Wait()
	if writes.Load() != 3 {
		t.Fatal("跨实例幂等或隔离失败", writes.Load())
	}
	for i, engine := range []*gin.Engine{one, two, one} {
		w := call(engine, "GET", "/limited", "", nil)
		if i < 2 && w.Code != 200 || i == 2 && (w.Code != 429 || w.Header().Get("Retry-After") == "") {
			t.Fatal(i, w.Code, w.Body)
		}
	}
	if w := call(two, "POST", "/api/logout", "logout", cookie); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if w := call(one, "GET", "/api/me", "", cookie); w.Code != 401 {
		t.Fatal(w.Code, w.Body)
	}
	offline := setup("web_bff", "test", true)
	for path, status := range map[string]int{"/healthz": 200, "/readyz": 200, "/api/me": 503} {
		if w := call(offline, "GET", path, "", nil); w.Code != status || strings.Contains(w.Body.String(), "127.0.0.1") {
			t.Fatal(path, w.Code, w.Body)
		}
	}
}
