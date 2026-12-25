package redis

import (
	"context"
	"errors"
	"testing"

	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel/codes"
	sdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestRedisTrace(t *testing.T) {
	sink := tracetest.NewInMemoryExporter()
	p := sdk.NewTracerProvider(sdk.WithSyncer(sink))
	defer p.Shutdown(t.Context())
	ctx, parent := p.Tracer("test").Start(t.Context(), "request")
	defer parent.End()
	run := hook{}.ProcessHook(func(context.Context, redis.Cmder) error { return redis.Nil })
	if err := run(ctx, redis.NewStringCmd(ctx, "get", "private-key")); !errors.Is(err, redis.Nil) {
		t.Fatal(err)
	}
	spans := sink.GetSpans()
	if len(spans) != 1 || spans[0].Name != "redis get" || spans[0].Status.Code == codes.Error || spans[0].Parent.SpanID() != parent.SpanContext().SpanID() {
		t.Fatal(spans)
	}
}
