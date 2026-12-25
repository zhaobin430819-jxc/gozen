package providers

import (
	"context"
	"errors"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/cache"
)

func (r *Resources) cache(c config.Config) *Unit {
	b := &Unit{ID: "cache"}
	server := c.RedisServers()[c.Cache.Instance]
	if c.Cache.Driver != "memory" && server.Enabled {
		b.Dependencies = []string{"redis." + c.Cache.Instance}
	}
	b.Init = func(ctx context.Context) error {
		return r.initCache(ctx, c.Cache, b, server.Required == nil || *server.Required)
	}
	return b
}
func (r *Resources) initCache(ctx context.Context, c config.Cache, b *Unit, required bool) error {
	remote := r.redis[c.Instance]
	var backend cache.Store = cache.NewMemory(c.MaxEntries)
	switch c.Driver {
	case "auto":
		if remote != nil {
			backend = remote
		}
	case "redis", "multi":
		if remote == nil {
			return errors.New("cache redis instance unavailable")
		}
		if c.Driver == "multi" {
			multi := &cache.Multi{Local: backend, Remote: remote}
			if c.InvalidationChannel != "" {
				stop, err := remote.Invalidate(ctx, c.InvalidationChannel, multi, required)
				if err != nil {
					return err
				}
				b.Shutdown = stop
			}
			backend = multi
		} else {
			backend = remote
		}
	}
	r.Cache = &cache.Cache{Store: backend, TTL: c.TTL, Namespace: c.Namespace, Jitter: c.Jitter}
	return nil
}
