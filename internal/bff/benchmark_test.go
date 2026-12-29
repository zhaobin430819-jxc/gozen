package bff_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	approuter "gozen.com/framework/internal/bff/app_bff/router"
	webrouter "gozen.com/framework/internal/bff/web_bff/router"
)

// BenchmarkHello 包含请求构造、路由、中间件、校验、业务调用及响应编码，不含网络和磁盘。
func BenchmarkHello(b *testing.B) {
	for _, tc := range []struct {
		name               string
		router             routerFactory
		method, path, body string
		status             int
	}{
		{"Web", webrouter.New, "GET", "/v1/hello?name=Ada&lang=en", "", 200},
		{"App", approuter.New, "POST", "/v1/hello", `{"name":"Ada","lang":"en"}`, 200},
		{"Invalid", approuter.New, "POST", "/v1/hello", `{"lang":"fr"}`, 400},
	} {
		b.Run(tc.name, func(b *testing.B) {
			r := helloRouter(b, tc.router, "/v1")
			b.ReportAllocs()
			for b.Loop() {
				req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Request-ID", "benchmark")
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				if w.Code != tc.status {
					b.Fatal(w.Code, w.Body)
				}
			}
		})
	}
}
