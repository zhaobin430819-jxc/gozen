package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/tracing"
	"gozen.com/framework/internal/pkg/requestid"
)

type Client struct {
	Before  []func(*http.Request) error
	After   []func(*http.Response) error
	Observe func(string, int, time.Duration)
	cfg     config.HTTPClient
	client  *http.Client
	log     *slog.Logger
}

func New(cfg config.HTTPClient, log *slog.Logger) *Client {
	tr := &http.Transport{Proxy: http.ProxyFromEnvironment, IdleConnTimeout: 90 * time.Second, ForceAttemptHTTP2: true}
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		tr = base.Clone()
	}
	tr.MaxIdleConns = cfg.MaxIdleConns
	tr.MaxIdleConnsPerHost = cfg.MaxIdlePerHost
	return &Client{cfg: cfg, client: &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, log: log}
}
func (c *Client) Close() error { c.client.CloseIdleConnections(); return nil }

type StatusError struct{ Code int }

func (e StatusError) Error() string { return fmt.Sprintf("HTTP status %d", e.Code) }

// JSON 将所有重试计入同一超时预算，只重试读取请求。日志不记录请求路径、凭据或正文。
func (c *Client) JSON(ctx context.Context, method, url string, headers http.Header, in, out any) error {
	var payload []byte
	var err error
	if in != nil {
		payload, err = json.Marshal(in)
		if err != nil {
			return err
		}
	}
	r := Request{Method: method, Path: url, Header: headers}
	if in != nil {
		r.Body = bytes.NewReader(payload)
		r.ContentType = "application/json"
	}
	return c.decode(ctx, r, out)
}

type Request struct {
	Method, Path, ContentType string
	Header                    http.Header
	Query                     url.Values
	Body                      io.Reader
}

// Stream 在回调返回后关闭响应体。流式读取、下载和普通请求共享超时与大小限制。
func (c *Client) Stream(ctx context.Context, r Request, consume func(io.Reader) error) error {
	if consume == nil {
		return errors.New("missing HTTP response handler")
	}
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	target, err := url.Parse(r.Path)
	if err != nil || target.User != nil {
		return errors.New("invalid HTTP target")
	}
	if c.cfg.BaseURL != "" {
		if target.IsAbs() || target.Host != "" {
			return errors.New("expected relative HTTP path")
		}
		base, err := url.Parse(strings.TrimRight(c.cfg.BaseURL, "/") + "/")
		if err != nil {
			return errors.New("invalid base URL")
		}
		target = base.ResolveReference(target)
	}
	query := target.Query()
	for key, values := range r.Query {
		query[key] = values
	}
	if len(r.Query) > 0 {
		target.RawQuery = query.Encode()
	}
	method := r.Method
	if method == "" {
		method = http.MethodGet
	}
	template, err := http.NewRequestWithContext(ctx, method, target.String(), r.Body)
	if err != nil {
		return errors.New("invalid HTTP request")
	}
	if r.Header != nil {
		template.Header = r.Header.Clone()
	}
	if r.ContentType != "" {
		template.Header.Set("Content-Type", r.ContentType)
	}
	for i := 0; ; i++ {
		req := template.Clone(ctx)
		if i > 0 && template.Body != nil {

			req.Body, err = template.GetBody()
			if err != nil {
				return err
			}
		}
		retry, err := c.attempt(ctx, req, consume)
		if err == nil {
			return nil
		}
		if !retry || (template.Body != nil && template.GetBody == nil) || i >= c.cfg.Retries || (method != http.MethodGet && method != http.MethodHead) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After((50 * time.Millisecond) << i):
		}
	}
}
func (c *Client) attempt(ctx context.Context, req *http.Request, consume func(io.Reader) error) (retry bool, err error) {
	method := req.Method
	for _, fn := range c.Before {
		if err = fn(req); err != nil {
			if req.Body != nil {
				req.Body.Close()
			}
			return false, err
		}
	}
	if id := requestid.From(ctx); id != "" {
		req.Header.Set("X-Request-ID", id)
	}
	start := time.Now()
	ctx, end := tracing.Client(ctx, "HTTP "+method, start, attribute.String("http.request.method", method), attribute.String("server.address", req.URL.Hostname()))
	propagation.TraceContext{}.Inject(ctx, propagation.HeaderCarrier(req.Header))
	status := 0
	defer func() {
		elapsed := time.Since(start)
		if c.Observe != nil {
			c.Observe(method, status, elapsed)
		}
		c.log.InfoContext(ctx, "http client", "method", method, "host", req.URL.Hostname(), "status", status, "latency", elapsed)
		end(err)
	}()
	resp, e := c.client.Do(req.WithContext(ctx))
	if e != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return true, errors.New("HTTP transport failed")
	}
	defer resp.Body.Close()
	status = resp.StatusCode
	trace.SpanFromContext(ctx).SetAttributes(attribute.Int("http.response.status_code", status))
	for _, fn := range c.After {
		if err = fn(resp); err != nil {
			return false, err
		}
	}
	if status < 200 || status >= 300 {
		return status == 502 || status == 503 || status == 504, StatusError{status}
	}
	if resp.ContentLength > c.cfg.MaxResponseBytes && method != http.MethodHead {
		return false, ErrTooLarge
	}
	return false, consume(&limited{src: resp.Body, left: c.cfg.MaxResponseBytes})
}

var ErrTooLarge = errors.New("HTTP response too large")

type limited struct {
	src  io.Reader
	left int64
}

func (l *limited) Read(dst []byte) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	if l.left == 0 {
		var probe [1]byte
		n, err := l.src.Read(probe[:])
		if n > 0 {
			return 0, ErrTooLarge
		}
		return 0, err
	}
	n, err := l.src.Read(dst[:min(int64(len(dst)), l.left)])
	l.left -= int64(n)
	return n, err
}
func (c *Client) decode(ctx context.Context, r Request, out any) error {
	return c.Stream(ctx, r, func(src io.Reader) error {
		data, err := io.ReadAll(src)
		if err != nil || out == nil || len(data) == 0 {
			return err
		}
		return json.Unmarshal(data, out)
	})
}
