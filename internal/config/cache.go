package config

import (
	"errors"
	"time"
)

type Cache struct {
	Namespace, InvalidationChannel string
	Jitter                         time.Duration
	Driver, Instance               string
	TTL                            time.Duration
	MaxEntries                     int
}

func cacheDefaults() map[string]any {
	return map[string]any{"cache.namespace": "", "cache.jitter": "0s", "cache.invalidationChannel": "", "cache.ttl": "5m", "cache.driver": "auto", "cache.instance": "default", "cache.maxEntries": 10000}
}
func (c Cache) validate(servers map[string]Redis) error {
	if c.Jitter < 0 || c.Jitter > 24*time.Hour || (c.InvalidationChannel != "" && c.Driver != "multi") {
		return errors.New("invalid cache jitter or invalidation channel")
	}
	if c.MaxEntries <= 0 || c.TTL <= 0 {
		return errors.New("cache.maxEntries and ttl must be positive")
	}
	switch c.Driver {
	case "auto", "memory":
	case "redis", "multi":
		if !servers[c.Instance].Enabled {
			return errors.New("cache requires enabled redis instance")
		}
	default:
		return errors.New("invalid cache.driver")
	}
	return nil
}
