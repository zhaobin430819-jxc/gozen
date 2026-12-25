package telemetry

import (
	"context"
	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/codes"
	sdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"gozen.com/framework/internal/infra/cache"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTrace(t *testing.T) {
	sink := tracetest.NewInMemoryExporter()
	p := sdk.NewTracerProvider(sdk.WithSyncer(sink))
	defer p.Shutdown(context.Background())
	o := Observer{tracer: p.Tracer("test")}
	r := gin.New()
	r.Use(o.Observe)
	r.GET("/items/:id", func(c *gin.Context) { c.Status(503) })
	req := httptest.NewRequest(http.MethodGet, "/items/42", nil)
	req.Header.Set("traceparent", "00-0123456789abcdef0123456789abcdef-1234567890abcdef-01")
	r.ServeHTTP(httptest.NewRecorder(), req)
	spans := sink.GetSpans()
	if len(spans) != 1 || spans[0].Name != "GET /items/:id" || spans[0].Status.Code != codes.Error || spans[0].Parent.SpanID().String() != "1234567890abcdef" {
		t.Fatal(spans)
	}
}
func TestCacheMetrics(t *testing.T) {
	c := &cache.Cache{Store: cache.NewMemory(3), TTL: time.Minute}
	ctx := t.Context()
	_, _ = c.Get(ctx, "key")
	if err := c.Set(ctx, "key", []byte("v"), 0); err != nil {
		t.Fatal(err)
	}
	_, _ = c.Get(ctx, "key")
	w := httptest.NewRecorder()
	(&Observer{}).metrics(nil, nil, c).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	for _, line := range []string{"cache_hits_total 1", "cache_misses_total 1", "cache_hit_ratio 0.5"} {
		if !strings.Contains(w.Body.String(), line) {
			t.Fatal(line)
		}
	}
}
