package config

import (
	"errors"
	"net/url"
	"strings"
)

type CORS struct {
	Enabled, Credentials bool
	Origins              []string
	// 根据本端实际组装的中间件决定额外请求头。
	Idempotency, RateLimit bool `mapstructure:"-"`
}

func corsDefaults() map[string]any {
	return map[string]any{
		"cors.enabled":     false,
		"cors.credentials": false,
		"cors.origins":     []string{},
	}
}

func (c CORS) validate() error {
	if c.Enabled {
		if len(c.Origins) == 0 {
			return errors.New("cors.origins required")
		}
		for _, o := range c.Origins {
			if o == "*" && !c.Credentials {
				continue
			}
			u, e := url.Parse(o)
			if e != nil || strings.Contains(o, "*") || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || o != u.Scheme+"://"+u.Host {
				return errors.New("invalid cors.origins (wildcard requires credentials=false)")
			}
		}
	}
	return nil
}
