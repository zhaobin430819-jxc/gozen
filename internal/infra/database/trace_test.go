package database

import (
	"testing"
	"time"

	sdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestQueryTrace(t *testing.T) {
	sink := tracetest.NewInMemoryExporter()
	p := sdk.NewTracerProvider(sdk.WithSyncer(sink))
	defer p.Shutdown(t.Context())
	ctx, parent := p.Tracer("test").Start(t.Context(), "request")
	defer parent.End()
	ormLog{}.Trace(ctx, time.Now(), func() (string, int64) { t.Fatal("不应读取 SQL 参数"); return "", 0 }, nil)
	spans := sink.GetSpans()
	if len(spans) != 1 || spans[0].Name != "mysql query" || spans[0].Parent.SpanID() != parent.SpanContext().SpanID() {
		t.Fatal(spans)
	}
}
