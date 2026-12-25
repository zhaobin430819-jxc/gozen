package providers

import (
	"context"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/redis"
	"maps"
	"slices"
)

func (r *Resources) servers(c config.Config) []*Unit {
	var plan []*Unit
	servers := c.RedisServers()
	for _, id := range slices.Sorted(maps.Keys(servers)) {
		cfg := servers[id]
		if !cfg.Enabled {
			continue
		}
		b := &Unit{ID: "redis." + id, Required: cfg.Required}
		b.Init = func(ctx context.Context) error {
			var client *redis.Client
			var err error
			if cfg.Required != nil && !*cfg.Required {
				client, err = redis.NewPool(cfg, c.Cache)
			} else {
				client, err = redis.New(ctx, cfg, c.Cache)
			}
			if err != nil {
				return err
			}
			r.redis[id] = client
			b.Ping = client.Ping
			b.Shutdown = func(context.Context) error { return client.Close() }
			return nil
		}
		plan = append(plan, b)
	}

	return plan
}
