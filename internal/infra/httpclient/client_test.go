package httpclient

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	sdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/pkg/requestid"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestClient(t *testing.T) {
	sink := tracetest.NewInMemoryExporter()
	p := sdk.NewTracerProvider(sdk.WithSyncer(sink))
	defer p.Shutdown(t.Context())
	ctx, span := p.Tracer("test").Start(requestid.With(t.Context(), "req"), "parent")
	defer span.End()
	var log bytes.Buffer
	c := New(config.HTTPClient{MaxResponseBytes: 50, Timeout: time.Second, Retries: 1}, slog.New(slog.NewTextHandler(&log, nil)))
	defer c.Close()
	calls := 0
	c.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("X-Request-ID") != "req" || r.Header.Get("Traceparent") == "" {
			t.Fatal(r.Header)
		}
		code := 503
		if calls == 2 {
			code = 200
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
	})
	var result struct{ OK bool }
	url := "https://example.org/private?q=secret"
	if err := c.JSON(ctx, "GET", url, nil, nil, &result); err != nil || !result.OK || calls != 2 {
		t.Fatal(err, calls)
	}
	if err := c.JSON(ctx, "POST", url, nil, result, nil); err == nil || calls != 3 {
		t.Fatal("写请求不应重试")
	}
	if strings.Contains(log.String(), "private") || strings.Contains(log.String(), "secret") || len(sink.GetSpans()) != 3 {
		t.Fatal(log.String())
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	c.client.Transport = transport(func(r *http.Request) (*http.Response, error) { return nil, r.Context().Err() })
	if !errors.Is(c.JSON(canceled, "GET", url, nil, nil, nil), context.Canceled) {
		t.Fatal("取消未传递")
	}
}
func TestRequestTypes(t *testing.T) {
	ctx := t.Context()
	c := New(config.HTTPClient{BaseURL: "https://example.org/v1/", MaxResponseBytes: 16, Timeout: time.Second}, slog.Default())
	defer c.Close()
	hits := 0
	c.Before = append(c.Before, func(r *http.Request) error { r.Header.Set("X-Test", "true"); return nil })
	c.After = append(c.After, func(*http.Response) error { hits++; return nil })
	c.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("X-Test") != "true" || r.URL.Host != "example.org" {
			t.Fatal(r.URL)
		}
		body := "{}"
		switch r.URL.Path {
		case "/v1/query":
			if r.URL.Query().Get("x") != "a b" {
				t.Fatal(r.URL)
			}
		case "/v1/form":
			if r.FormValue("x") != "a b" {
				t.Fatal(r.Form)
			}
		case "/v1/upload":
			file, _, err := r.FormFile("doc")
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			data, err := io.ReadAll(file)
			if err != nil || string(data) != "abc" || r.FormValue("x") != "a b" {
				t.Fatal(err)
			}
		case "/v1/large":
			body = strings.Repeat("x", 17)
		default:
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	params := url.Values{"x": {"a b"}}
	if err := c.Query(ctx, "query", nil, params, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Form(ctx, "form", nil, params, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Multipart(ctx, "upload", nil, params, []File{{"doc", "test.txt", strings.NewReader("abc")}}, nil); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := c.Download(ctx, "large", nil, &buf); !errors.Is(err, ErrTooLarge) || buf.Len() != 16 || hits != 4 {
		t.Fatal(err, hits, buf.Len())
	}
	if err := c.Download(ctx, "//other.example.org", nil, &buf); err == nil {
		t.Fatal("不允许切换目标主机")
	}
}
