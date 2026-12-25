package config

import (
	"errors"
	"time"
)

type Redis struct {
	Required       *bool
	Enabled        bool
	Addr, Username string
	Password       string `mapstructure:"-"`
	DB, PoolSize   int
	Timeout        time.Duration
}

func redisDefaults() map[string]any {
	return map[string]any{
		"redis.required": true,
		"redis.enabled":  true,
		"redis.addr":     "127.0.0.1:6379",
		"redis.username": "",
		"redis.db":       0,
		"redis.poolSize": 10,
		"redis.timeout":  "2s",
	}
}

func (r Redis) validate(cache Cache) error {
	if r.Enabled && (!validAddr(r.Addr, false) || r.DB < 0 || r.PoolSize < 1 || r.Timeout <= 0 || cache.TTL <= 0) {
		return errors.New("invalid redis.addr, db, poolSize, timeout or cache.ttl")
	}
	return nil
}
