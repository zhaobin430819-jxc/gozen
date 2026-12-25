package providers

import (
	"context"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/telemetry"
	"log/slog"
)

func (r *Resources) telemetry(name string, c config.Config, log *slog.Logger) *Unit {
	b := &Unit{ID: "telemetry", Dependencies: []string{"cache", "httpclient"}}
	b.Init = func(ctx context.Context) error {
		o, err := telemetry.Start(ctx, name, c, r.db, r.redis, log, r.Cache)
		if err != nil {
			return err
		}
		r.observer = o
		for _, client := range r.clients {
			client.Observe = o.ObserveClient
		}
		b.Shutdown = o.Shutdown
		return nil
	}
	return b
}
