package bff_test

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	approuter "gozen.com/framework/internal/bff/app_bff/router"
	webrouter "gozen.com/framework/internal/bff/web_bff/router"
	"gozen.com/framework/internal/bootstrap"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/pkg/httpkit"
	"gozen.com/framework/internal/pkg/openapi"
)

func apiRouter(t *testing.T, name string, cfg config.Config, custom ...gin.HandlerFunc) *gin.Engine {
	t.Helper()
	build := webrouter.New
	if name == "app_bff" {
		build = approuter.New
	}
	cfg.Env = "test"
	cfg.Server.Prefix = "/v1"
	cfg.APIState.Driver = "memory"
	if cfg.APIState.MaxEntries == 0 {
		cfg.APIState.MaxEntries = 100
	}
	return helloRouter(t, func(d *bootstrap.Dependencies) *gin.Engine {
		d.HTTP.Docs = openapi.New()
		d.Server = cfg.Server
		d.CORS = cfg.CORS
		if err := d.ConfigureAPI(name, cfg, custom); err != nil {
			t.Fatal(err)
		}
		r := build(d)
		d.HTTP.Docs.Mount(r, name)
		return r
	}, "/v1")
}

func callAPI(r http.Handler, method, path, body string, keys ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept-Language", "en")
	for _, key := range keys {
		req.Header.Add("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func checkAPI(t *testing.T, w *httptest.ResponseRecorder, status, code int) {
	t.Helper()
	var got struct {
		Code int
		Msg  string
	}
	if w.Code != status || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Code != code || (code != 0 && w.Header().Get("Content-Language") != "en") {
		t.Fatalf("期望 %d/%d，实际 %d %s", status, code, w.Code, w.Body)
	}
}

func TestAPIRouteIsolation(t *testing.T) {
	cfg := config.Config{
		Session:     config.Session{Enabled: true, RequireLogin: true, TTL: time.Minute},
		RateLimit:   config.RateLimit{Enabled: true, Limit: 1, Window: time.Minute},
		Idempotency: config.Idempotency{Enabled: true, RequireKey: true, TTL: time.Minute},
		CORS:        config.CORS{Enabled: true, Origins: []string{"https://example.org"}},
	}
	web := apiRouter(t, "web_bff", cfg, func(c *gin.Context) { t.Error("会话验证失败后进入了自定义中间件") })
	req := httptest.NewRequest("OPTIONS", "/v1/hello/en", nil)
	req.Header.Set("Origin", "https://example.org")
	req.Header.Set("Access-Control-Request-Method", "POST")
	w := httptest.NewRecorder()
	web.ServeHTTP(w, req)
	if w.Code != 204 || !strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), "Idempotency-Key") || !strings.Contains(w.Header().Get("Access-Control-Expose-Headers"), "Retry-After") {
		t.Fatal(w.Code, w.Header())
	}
	checkAPI(t, callAPI(web, "POST", "/v1/hello/en", ""), 401, 40100)
	w = callAPI(web, "POST", "/v1/hello/zh", "")
	checkAPI(t, w, 429, 42900)
	if w.Header().Get("Retry-After") != "60" {
		t.Fatal(w.Header())
	}
	checkAPI(t, callAPI(web, "GET", "/v1/hello", ""), 401, 40100)
	checkAPI(t, callAPI(web, "GET", "/v1/missing", ""), 404, 40400)
	for range 2 {
		for _, p := range []string{"/healthz", "/readyz", "/docs", "/openapi.json"} {
			if w := callAPI(web, "GET", p, ""); w.Code != 200 || w.Header().Get("Set-Cookie") != "" {
				t.Fatal(p, w.Code)
			}
		}
	}
	var doc struct {
		Paths map[string]map[string]operation
	}
	if err := json.Unmarshal(callAPI(web, "GET", "/openapi.json", "").Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	get := doc.Paths["/v1/hello"]["get"]
	post := doc.Paths["/v1/hello/{lang}"]["post"]
	if _, ok := get.Responses["409"]; ok {
		t.Fatal("只读请求不应要求幂等键")
	}
	for _, code := range []string{"401", "409", "429", "503"} {
		if _, ok := post.Responses[code]; !ok {
			t.Errorf("未声明 %s", code)
		}
	}
	found := map[string]bool{}
	for _, p := range post.Parameters {
		if p.Required {
			found[p.In+"/"+p.Name] = true
		}
	}
	cfg.Env = "test"
	if !found["cookie/"+cfg.SessionCookieName("web_bff")] || !found["header/Idempotency-Key"] {
		t.Fatal(post.Parameters)
	}
	app := apiRouter(t, "app_bff", config.Config{})
	for range 2 {
		checkAPI(t, callAPI(app, "POST", "/v1/hello", "{}", "bad key"), 200, 0)
	}
}

func TestAPIIdempotency(t *testing.T) {
	var subject atomic.Value
	subject.Store("one")
	cfg := config.Config{Idempotency: config.Idempotency{Enabled: true, RequireKey: true, TTL: time.Minute}}
	app := apiRouter(t, "app_bff", cfg, func(c *gin.Context) {
		c.Request = c.Request.WithContext(httpkit.WithSubject(c.Request.Context(), subject.Load().(string)))
	})
	post := func(body string, keys ...string) *httptest.ResponseRecorder {
		return callAPI(app, "POST", "/v1/hello", body, keys...)
	}
	for _, keys := range [][]string{nil, {""}, {"bad key"}, {"one", "two"}, {strings.Repeat("x", 129)}} {
		checkAPI(t, post("{}", keys...), 400, 40000)
	}
	checkAPI(t, post("{", "retry"), 400, 40000)
	checkAPI(t, post("{}", "retry"), 200, 0)
	checkAPI(t, post("{}", "retry"), 409, 40900)
	subject.Store("two")
	checkAPI(t, post("{}", "retry"), 200, 0)
	var successes, duplicates atomic.Int32
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			switch post("{}", "concurrent").Code {
			case 200:
				successes.Add(1)
			case 409:
				duplicates.Add(1)
			}
		})
	}
	wg.Wait()
	if successes.Load() != 1 || duplicates.Load() != 31 {
		t.Fatal(successes.Load(), duplicates.Load())
	}
	cfg.APIState.MaxEntries = 1
	cfg.Idempotency.RequireKey = false
	app = apiRouter(t, "app_bff", cfg)
	checkAPI(t, post("{}"), 200, 0)
	checkAPI(t, post("{}", "first"), 200, 0)
	checkAPI(t, post("{}", "second"), 503, 50300)
	checkAPI(t, post("{}", "first"), 409, 40900)
}

func TestProjectSessionCookies(t *testing.T) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	project := func(namespace string) *gin.Engine {
		return helloRouter(t, func(d *bootstrap.Dependencies) *gin.Engine {
			cfg := config.Config{Env: "dev", Server: d.Server, Session: config.Session{Enabled: true, Secure: true, TTL: time.Minute},
				APIState: config.APIState{Namespace: namespace, Driver: "memory", MaxEntries: 10}}
			if err := d.ConfigureAPI("web_bff", cfg, nil); err != nil {
				t.Fatal(err)
			}
			r := gin.New()
			api := r.Group(d.Server.Prefix, d.API...)
			api.POST("/login", func(c *gin.Context) {
				if err := d.Sessions.Issue(c, namespace); err != nil {
					d.HTTP.Fail(c, err, nil)
					return
				}
				d.HTTP.Success(c, nil)
			})
			api.GET("/me", func(c *gin.Context) { d.HTTP.Success(c, httpkit.Subject(c.Request.Context())) })
			return r
		}, "/v1")
	}
	one, two := project("shop"), project("store")
	for _, method := range []string{"POST", "GET"} {
		for _, app := range []struct {
			r             *gin.Engine
			port, subject string
		}{{one, "8180", "shop"}, {two, "9180", "store"}} {
			path := "/login"
			if method == "GET" {
				path = "/me"
			}
			u, err := url.Parse("https://localhost:" + app.port + "/v1" + path)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(method, u.String(), nil)
			for _, cookie := range jar.Cookies(u) {
				req.AddCookie(cookie)
			}
			w := httptest.NewRecorder()
			app.r.ServeHTTP(w, req)
			jar.SetCookies(u, w.Result().Cookies())
			if w.Code != 200 || method == "GET" && !strings.Contains(w.Body.String(), app.subject) {
				t.Errorf("%s %s %d %s", app.subject, method, w.Code, w.Body)
			}
		}
	}
}

// 公开入口和受保护的子组允许使用同一业务前缀。
func TestPublicAndProtectedDocs(t *testing.T) {
	r := helloRouter(t, func(d *bootstrap.Dependencies) *gin.Engine {
		cfg := config.Config{Env: "test", Server: d.Server, APIState: config.APIState{Driver: "memory", MaxEntries: 10},
			Session:     config.Session{Enabled: true, CookieName: "shop_sid", RequireLogin: true, TTL: time.Minute},
			RateLimit:   config.RateLimit{Enabled: true, Limit: 10, Window: time.Minute},
			Idempotency: config.Idempotency{Enabled: true, RequireKey: true, TTL: time.Minute}}
		d.HTTP.Docs = openapi.New()
		if err := d.ConfigureAPI("web_bff", cfg, nil); err != nil {
			t.Fatal(err)
		}
		r := gin.New()
		plain := r.Group("/v1")
		guarded := r.Group("/v1", d.API...).Group("/private")
		op := openapi.Operation{Response: struct{}{}}
		d.HTTP.Docs.Handle(plain, "POST", "/login", func(c *gin.Context) {
			if err := d.Sessions.Issue(c, "demo"); err != nil {
				d.HTTP.Fail(c, err, nil)
				return
			}
			d.HTTP.Success(c, nil)
		}, op)
		d.HTTP.Docs.Handle(guarded, "POST", "/write", d.HTTP.Health, op)
		d.HTTP.Docs.Mount(r, "test")
		return r
	}, "/v1")
	checkAPI(t, callAPI(r, "POST", "/v1/private/write", ""), 401, 40100)
	login := httptest.NewRequest("POST", "/v1/login", nil)
	login.AddCookie(&http.Cookie{Name: "shop_sid", Value: "expired"})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, login)
	cookies := w.Result().Cookies()
	if w.Code != 200 || len(cookies) != 1 || cookies[0].Name != "shop_sid" {
		t.Fatal("公开登录未覆盖失效会话", w.Code)
	}
	write := httptest.NewRequest("POST", "/v1/private/write", nil)
	write.AddCookie(cookies[0])
	write.Header.Set("Idempotency-Key", "new")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, write)
	checkAPI(t, w, 200, 0)
	var doc struct {
		Paths map[string]map[string]operation
	}
	if err := json.Unmarshal(callAPI(r, "GET", "/openapi.json", "").Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	public := doc.Paths["/v1/login"]["post"]
	protected := doc.Paths["/v1/private/write"]["post"]
	if len(public.Parameters) != 0 || len(public.Responses) != 1 {
		t.Error("公开登录继承了业务组的参数或错误")
	}
	if len(protected.Parameters) != 2 || protected.Parameters[0].Name != "shop_sid" || !protected.Parameters[0].Required {
		t.Fatal("子组未继承业务参数")
	}
	for _, code := range []string{"400", "401", "409", "429", "503"} {
		if _, ok := protected.Responses[code]; !ok {
			t.Errorf("子组缺少 %s", code)
		}
	}
}

func TestIdempotencyAfterCustomMiddleware(t *testing.T) {
	r := helloRouter(t, func(d *bootstrap.Dependencies) *gin.Engine {
		cfg := config.Config{Env: "test", Server: d.Server, APIState: config.APIState{Driver: "memory", MaxEntries: 10},
			Idempotency: config.Idempotency{Enabled: true, RequireKey: true, TTL: time.Minute}}
		mapError := func(c *gin.Context) {
			c.Next()
			if !c.Writer.Written() {
				if c.Query("fail") == "server" {
					c.AbortWithStatus(500)
				} else {
					c.AbortWithStatus(422)
				}
			}
		}
		if err := d.ConfigureAPI("web_bff", cfg, []gin.HandlerFunc{mapError}); err != nil {
			t.Fatal(err)
		}
		r := gin.New()
		r.Group("/v1", d.API...).POST("/write", func(c *gin.Context) {
			if c.Query("fail") != "" {
				c.Status(400)
				return
			}
			d.HTTP.Success(c, nil)
		})
		return r
	}, "/v1")
	for _, step := range []struct {
		key, fail string
		want      int
	}{{"one", "server", 500}, {"one", "", 409}, {"two", "client", 422}, {"two", "", 200}, {"two", "", 409}} {
		w := callAPI(r, "POST", "/v1/write?fail="+step.fail, "", step.key)
		if w.Code != step.want {
			t.Errorf("%+v 实际 %d", step, w.Code)
		}
	}
}
