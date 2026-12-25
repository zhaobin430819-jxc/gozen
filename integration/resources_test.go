//go:build integration

package integration

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	sdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"gozen.com/framework/internal/bootstrap"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/cache"
)

// 使用独立测试服务验证多连接池、两级缓存及数据库和缓存的调用链。
func TestNamedResources(t *testing.T) {
	file := filepath.Join(t.TempDir(), "test.yaml")
	if err := os.WriteFile(file, []byte("mysql: {default: {enabled: true}, orders: {enabled: true}}\nredis: {default: {enabled: true}, session: {enabled: true}}\ncache: {driver: multi, instance: session}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", "ORDERS_"} {
		t.Setenv("WEB_BFF_MYSQL_"+id+"DSN", os.Getenv("INTEGRATION_MYSQL_DSN"))
	}
	for _, id := range []string{"", "SESSION_"} {
		for _, key := range []string{"ADDR", "USERNAME", "PASSWORD"} {
			t.Setenv("WEB_BFF_REDIS_"+id+key, os.Getenv("INTEGRATION_REDIS_"+key))
		}
	}
	c, err := config.Load("web_bff", config.Options{File: file})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	r, err := bootstrap.Open(ctx, "web_bff", c, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err = r.Check(ctx); err != nil {
		t.Fatal(err)
	}
	db, ok := r.MySQL("orders")
	primary, _ := r.MySQL()
	secondary, _ := r.Redis("session")
	main, _ := r.Redis()
	if !ok || db == primary || main == nil || secondary == nil || main == secondary {
		t.Fatal("未获得独立连接池")
	}
	exporter := tracetest.NewInMemoryExporter()
	provider := sdk.NewTracerProvider(sdk.WithSyncer(exporter))
	defer provider.Shutdown(ctx)
	ctx, parent := provider.Tracer("test").Start(ctx, "request")
	defer parent.End()
	var value int
	if err = db.Session(ctx).Raw("SELECT 1").Scan(&value).Error; err != nil || value != 1 {
		t.Fatal(err)
	}
	key := "gozen:test:" + uuid.NewString()
	if err = secondary.Set(ctx, key, []byte("value"), time.Minute); err != nil {
		t.Fatal(err)
	}
	defer secondary.Delete(ctx, key)
	if v, err := r.Cache.Get(ctx, key); err != nil || string(v) != "value" {
		t.Fatal(err)
	}
	if err = r.Cache.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Cache.Get(ctx, key); !errors.Is(err, cache.ErrMiss) {
		t.Fatal(err)
	}
	spans := map[string]bool{}
	for _, s := range exporter.GetSpans() {
		if s.Parent.SpanID() == parent.SpanContext().SpanID() {
			spans[s.Name] = true
		}
	}
	if !spans["mysql query"] || !spans["redis set"] {
		t.Fatal(spans)
	}
}

// 使用本机空闲端口模拟两个可选依赖离线，连接池仍应可获取。
func TestOptionalPools(t *testing.T) {
	file := filepath.Join(t.TempDir(), "optional.yaml")
	if err := os.WriteFile(file, []byte("mysql: {required: false}\nredis: {required: false}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WEB_BFF_MYSQL_DSN", "tcp("+address(t)+")/sample")
	t.Setenv("WEB_BFF_REDIS_ADDR", address(t))
	t.Setenv("WEB_BFF_REDIS_PASSWORD", "")
	c, err := config.Load("web_bff", config.Options{File: file})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	r, err := bootstrap.Open(ctx, "web_bff", c, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	db, ok := r.MySQL()
	client, found := r.Redis()
	if !ok || !found || db.Ping(ctx) == nil || client.Ping(ctx) == nil {
		t.Fatal("期望已注册的离线连接池")
	}
	if err = r.Check(ctx); err != nil {
		t.Fatal(err)
	}
}
