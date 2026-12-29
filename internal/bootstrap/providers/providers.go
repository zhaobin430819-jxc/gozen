package providers

import (
	"context"
	"github.com/gin-gonic/gin"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/cache"
	"gozen.com/framework/internal/infra/database"
	"gozen.com/framework/internal/infra/httpclient"
	"gozen.com/framework/internal/infra/redis"
	"gozen.com/framework/internal/infra/storage"
	"gozen.com/framework/internal/infra/telemetry"
	"log/slog"
)

type Resources struct {
	Storage    *storage.Local
	db         map[string]*database.Database
	redis      map[string]*redis.Client
	Cache      *cache.Cache
	HTTPClient *httpclient.Client
	observer   *telemetry.Observer

	clients map[string]*httpclient.Client
}

func instance(ids []string) string {
	if len(ids) == 0 {
		return "default"
	}
	if len(ids) != 1 {
		return ""
	}
	return ids[0]
}
func (r *Resources) MySQL(ids ...string) (*database.Database, bool) {
	db, ok := r.db[instance(ids)]
	return db, ok
}
func (r *Resources) Redis(ids ...string) (*redis.Client, bool) {
	client, ok := r.redis[instance(ids)]
	return client, ok
}

func (r *Resources) Observers() []gin.HandlerFunc {
	if r.observer == nil {
		return nil
	}
	return []gin.HandlerFunc{r.observer.Observe}
}

func (r *Resources) HTTP(ids ...string) (*httpclient.Client, bool) {
	v, ok := r.clients[instance(ids)]
	return v, ok
}

type Unit struct {
	ID           string
	Dependencies []string
	Required     *bool
	Init         func(context.Context) error
	Ping         func(context.Context) error
	Shutdown     func(context.Context) error
}

func (b *Unit) Name() string                    { return b.ID }
func (b *Unit) Start(ctx context.Context) error { return b.Init(ctx) }
func (b *Unit) Health(ctx context.Context) error {
	if b.Ping != nil {
		return b.Ping(ctx)
	}
	return ctx.Err()
}
func (b *Unit) Close(ctx context.Context) error {
	if b.Shutdown != nil {
		return b.Shutdown(ctx)
	}
	return nil
}

func Plan(r *Resources, name string, c config.Config, log *slog.Logger) []*Unit {
	r.db = map[string]*database.Database{}
	r.redis = map[string]*redis.Client{}
	r.clients = map[string]*httpclient.Client{}
	plan := r.databases(c, log)
	plan = append(plan, r.servers(c)...)
	plan = append(plan, r.cache(c))
	if c.Storage.Enabled {
		plan = append(plan, r.storage(name, c))
	}
	plan = append(plan, r.httpClients(c, log)...)
	if c.Telemetry.Tracing || c.Telemetry.MetricsAddr != "" {
		plan = append(plan, r.telemetry(name, c, log))
	}
	return plan
}
