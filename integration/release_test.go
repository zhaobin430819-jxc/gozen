//go:build integration

package integration

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gozen.com/framework/internal/bootstrap"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/cache"
)

func TestCollector(t *testing.T) {
	if os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") == "" {
		t.Skip("未启用外部采集器")
	}
	c := config.Config{Telemetry: config.Telemetry{Tracing: true}}
	r, err := bootstrap.Open(t.Context(), "gozen-otlp-check", c, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	engine := gin.New()
	engine.Use(r.Observers()...)
	engine.GET("/probe", func(g *gin.Context) { g.Status(200) })
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/probe", nil))
	if err = r.Close(); err != nil || w.Code != 200 {
		t.Fatal(err)
	}
}

func TestReadRouting(t *testing.T) {
	dsn := os.Getenv("INTEGRATION_MYSQL_DSN")
	if dsn == "" {
		t.Skip("缺少测试数据库")
	}
	file := filepath.Join(t.TempDir(), "routing.yaml")
	if err := os.WriteFile(file, []byte(`mysql:
  default: {replicas: [one, two], maxOpen: 1, maxIdle: 1}
  one: {maxOpen: 1, maxIdle: 1}
  two: {maxOpen: 1, maxIdle: 1}
redis: {enabled: false}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "ONE_", "TWO_"} {
		t.Setenv("WEB_BFF_MYSQL_"+suffix+"DSN", dsn)
	}
	c, err := config.Load("web_bff", config.Options{File: file})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	r, err := bootstrap.Open(ctx, "test", c, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	db, _ := r.MySQL()
	one, _ := r.MySQL("one")
	two, _ := r.MySQL("two")
	id := func(session *gorm.DB) int64 {
		var n int64
		if err := session.Raw("SELECT CONNECTION_ID()").Scan(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	primary := id(db.Primary(ctx))
	a, b := id(one.Session(ctx)), id(two.Session(ctx))
	if a == b || primary == a || primary == b || id(db.Session(ctx)) != a || id(db.Session(ctx)) != b {
		t.Fatal("从库轮询异常")
	}
	if err := db.Session(ctx).Exec("SET @gozen_route = 17").Error; err != nil {
		t.Fatal(err)
	}
	var marker int
	if err := db.Primary(ctx).Raw("SELECT @gozen_route").Scan(&marker).Error; err != nil || marker != 17 {
		t.Fatal("写操作未走主库", err)
	}
	if err := db.WithinTransaction(ctx, func(tx context.Context) error {
		if id(db.Session(tx)) != primary || id(db.Primary(tx)) != primary {
			return errors.New("事务未绑定主库")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCacheInvalidation(t *testing.T) {
	addr := os.Getenv("INTEGRATION_REDIS_ADDR")
	if addr == "" {
		t.Skip("缺少测试缓存")
	}
	c := config.Config{Redis: config.Redis{Enabled: true, Addr: addr, Username: os.Getenv("INTEGRATION_REDIS_USERNAME"), Password: os.Getenv("INTEGRATION_REDIS_PASSWORD"), Timeout: time.Second, PoolSize: 4}, Cache: config.Cache{Driver: "multi", Instance: "default", Namespace: uuid.NewString(), InvalidationChannel: uuid.NewString(), MaxEntries: 10, TTL: time.Minute}}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	open := func() *cache.Cache {
		r, err := bootstrap.Open(ctx, "test", c, slog.Default())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := r.Close(); err != nil {
				t.Error(err)
			}
		})
		return r.Cache
	}
	first, second := open(), open()
	remote := &cache.Cache{Store: first.Store.(*cache.Multi).Remote, TTL: time.Minute, Namespace: c.Cache.Namespace}
	defer remote.DeleteMany(ctx, "x", "y")
	for _, k := range []string{"x", "y"} {
		if err := remote.Set(ctx, k, []byte(k), 0); err != nil {
			t.Fatal(err)
		}
	}
	if hits, err := remote.GetMany(ctx, "x", "y", "z"); err != nil || len(hits) != 2 {
		t.Fatal(err, hits)
	}
	if ttl, err := remote.Remaining(ctx, "x"); err != nil || ttl <= 0 {
		t.Fatal(err, ttl)
	}
	if err := remote.DeleteMany(ctx, "x", "y"); err != nil {
		t.Fatal(err)
	}
	if ok, err := remote.Exists(ctx, "x"); err != nil || ok {
		t.Fatal(err)
	}

	defer first.Delete(ctx, "k")
	if err := first.Set(ctx, "k", []byte("before"), 0); err != nil {
		t.Fatal(err)
	}
	if v, err := second.Get(ctx, "k"); err != nil || string(v) != "before" {
		t.Fatal(err)
	}
	if err := first.Set(ctx, "k", []byte("after"), 0); err != nil {
		t.Fatal(err)
	}
	for {
		v, err := second.Get(ctx, "k")
		if err != nil {
			t.Fatal(err)
		}
		if string(v) == "after" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := first.Delete(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	for {
		_, err := second.Get(ctx, "k")
		if errors.Is(err, cache.ErrMiss) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
