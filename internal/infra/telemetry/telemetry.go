package telemetry

import (
	"context"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"gozen.com/framework/internal/config"
	cachekit "gozen.com/framework/internal/infra/cache"
	"gozen.com/framework/internal/infra/database"
	"gozen.com/framework/internal/infra/redis"
	"gozen.com/framework/internal/pkg/buildinfo"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"
)

type Observer struct {
	server   *http.Server
	provider *sdk.TracerProvider
	tracer   trace.Tracer
	outbound *prometheus.HistogramVec
	requests *prometheus.CounterVec
	latency  *prometheus.HistogramVec
	active   prometheus.Gauge
}

// Start 每个进程使用独立的指标注册表和追踪提供器。
func Start(ctx context.Context, name string, c config.Config, db map[string]*database.Database, cache map[string]*redis.Client, log *slog.Logger, stores ...*cachekit.Cache) (*Observer, error) {
	o := &Observer{}
	if c.Telemetry.Tracing {
		exp, err := otlptracehttp.New(ctx)
		if err != nil {
			return nil, err
		}
		res := resource.NewSchemaless(attribute.String("service.name", name), attribute.String("service.version", buildinfo.Version), attribute.String("deployment.environment.name", c.Env))
		o.provider = sdk.NewTracerProvider(sdk.WithResource(res), sdk.WithBatcher(exp))
		o.tracer = o.provider.Tracer(name)
	}
	if addr := c.Telemetry.MetricsAddr; addr != "" {
		ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
		if err != nil {
			return nil, errors.Join(err, o.Close())
		}
		mux := http.NewServeMux()
		mux.Handle("GET /metrics", o.metrics(db, cache, stores...))
		o.server = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
		go func() {
			if err := o.server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Error("metrics stopped", "error", err)
			}
		}()
	}
	return o, nil
}
func (o *Observer) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return o.Shutdown(ctx)
}
func (o *Observer) Shutdown(ctx context.Context) error {
	var err error
	if o.server != nil {
		err = o.server.Close()
	}
	if o.provider != nil {
		err = errors.Join(err, o.provider.Shutdown(ctx))
	}
	return err
}

func (o *Observer) metrics(db map[string]*database.Database, cache map[string]*redis.Client, stores ...*cachekit.Cache) http.Handler {
	reg := prometheus.NewRegistry()
	if len(stores) > 0 {
		c := stores[0]
		if m, ok := c.Store.(*cachekit.Multi); ok && m.Publish != nil {
			reg.MustRegister(
				prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "cache_invalidation_publish_errors_total", Help: "缓存失效通知发布失败次数"}, func() float64 { return float64(m.PublishErrors()) }),
				prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "cache_invalidation_reconnects_total", Help: "缓存失效频道重新订阅成功次数"}, func() float64 { return float64(m.Reconnects()) }),
			)
		}
		reg.MustRegister(prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "cache_hits_total", Help: "缓存命中次数"}, func() float64 { return float64(c.Stats().Hits) }),
			prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "cache_misses_total", Help: "缓存未命中次数"}, func() float64 { return float64(c.Stats().Misses) }),
			prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "cache_hit_ratio", Help: "进程累计缓存命中率"}, func() float64 { return c.Stats().HitRate() }))
	}
	o.requests = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "http_requests_total", Help: "请求总数"}, []string{"method", "route", "status"})
	o.latency = prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "http_request_duration_seconds", Help: "请求耗时（秒）"}, []string{"method", "route"})
	o.active = prometheus.NewGauge(prometheus.GaugeOpts{Name: "http_requests_in_flight", Help: "正在处理的请求数"})
	o.outbound = prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "http_client_request_duration_seconds", Help: "出站请求耗时（秒）"}, []string{"method", "status"})
	reg.MustRegister(o.outbound, o.requests, o.latency, o.active, collectors.NewGoCollector())
	for id, pool := range db {
		reg.MustRegister(collectors.NewDBStatsCollector(pool.Pool(), "mysql."+id))
	}
	for id, cache := range cache {
		prometheus.WrapRegistererWith(prometheus.Labels{"instance_name": id}, reg).MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "redis_pool_connections", Help: "连接总数"}, func() float64 { return float64(cache.PoolStats().TotalConns) }),
			prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "redis_pool_idle_connections", Help: "空闲连接数"}, func() float64 { return float64(cache.PoolStats().IdleConns) }))
	}
	return promhttp.HandlerFor(reg, promhttp.HandlerOpts{})
}

func (o *Observer) Observe(c *gin.Context) {
	route, method := c.FullPath(), c.Request.Method
	if route == "" {
		route = "unmatched"
		method = "OTHER"
	}
	if o.requests != nil {
		start := time.Now()
		o.active.Inc()
		defer func() {
			o.active.Dec()
			o.requests.WithLabelValues(method, route, strconv.Itoa(c.Writer.Status())).Inc()
			o.latency.WithLabelValues(method, route).Observe(time.Since(start).Seconds())
		}()
	}
	if o.tracer != nil {
		ctx := propagation.TraceContext{}.Extract(c.Request.Context(), propagation.HeaderCarrier(c.Request.Header))
		ctx, span := o.tracer.Start(ctx, method+" "+route, trace.WithSpanKind(trace.SpanKindServer), trace.WithAttributes(attribute.String("http.route", route), attribute.String("http.request.method", method)))
		c.Request = c.Request.WithContext(ctx)
		defer func() {
			status := c.Writer.Status()
			span.SetAttributes(attribute.Int("http.response.status_code", status))
			if status >= 500 {
				span.SetStatus(codes.Error, http.StatusText(status))
			}
			span.End()
		}()
	}
	c.Next()
}

func (o *Observer) ObserveClient(method string, status int, elapsed time.Duration) {
	if o.outbound != nil {
		o.outbound.WithLabelValues(method, strconv.Itoa(status)).Observe(elapsed.Seconds())
	}
}
