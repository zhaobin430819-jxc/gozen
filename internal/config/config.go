package config

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"regexp"
	"strconv"
	"strings"
)

type Config struct {
	APIState            APIState
	Session             Session
	RateLimit           RateLimit
	Idempotency         Idempotency
	Storage             Storage
	Health              Health
	HTTPClientInstances map[string]HTTPClient
	MySQLInstances      map[string]MySQL
	RedisInstances      map[string]Redis
	Banner              Banner
	Docs                Docs
	HTTPClient          HTTPClient
	Env                 string
	Server              Server
	Log                 Log
	MySQL               MySQL
	Redis               Redis
	Cache               Cache
	Runtime             Runtime
	CORS                CORS
	Telemetry           Telemetry
	File                string `mapstructure:"-"`
}

// 新增配置块时，在这里合并默认值，以便加载器自动绑定对应的环境变量。
func defaults(name string) map[string]any {
	values := map[string]any{"env": "local"}
	maps.Copy(values, apiDefaults())
	maps.Copy(values, healthDefaults())
	maps.Copy(values, serverDefaults(name))
	maps.Copy(values, logDefaults())
	maps.Copy(values, mysqlDefaults())
	maps.Copy(values, redisDefaults())
	maps.Copy(values, cacheDefaults())
	maps.Copy(values, clientDefaults())
	maps.Copy(values, BannerDefaults())
	values["docs.enabled"] = false
	maps.Copy(values, runtimeDefaults(name))
	maps.Copy(values, corsDefaults())
	maps.Copy(values, telemetryDefaults())
	return values
}

func (c Config) Validate() error {
	if !validEnv(c.Env) {
		return errors.New("invalid env")
	}
	if err := c.Server.validate(); err != nil {
		return err
	}
	if err := c.Telemetry.validate(c.Server.Addr); err != nil {
		return err
	}
	if err := c.Log.validate(); err != nil {
		return err
	}
	if c.Health.Interval <= 0 || c.Health.Timeout <= 0 || c.Health.CloseTimeout <= 0 {
		return errors.New("invalid health duration")
	}
	dbs := c.Databases()
	for id, db := range dbs {
		seen := map[string]bool{}
		for _, replica := range db.Replicas {
			if replica == id || seen[replica] || !dbs[replica].Enabled || len(dbs[replica].Replicas) > 0 {
				return fmt.Errorf("invalid replica %q for %s", replica, id)
			}
			seen[replica] = true
		}
		if err := db.validate(); err != nil {
			return fmt.Errorf("mysql.%s: %w", id, err)
		}
	}
	for id, r := range c.RedisServers() {
		if err := r.validate(c.Cache); err != nil {
			return fmt.Errorf("redis.%s: %w", id, err)
		}
	}
	if err := c.Cache.validate(c.RedisServers()); err != nil {
		return err
	}
	for id, client := range c.HTTPClientInstances {
		if err := client.validate(); err != nil {
			return fmt.Errorf("httpClient.%s: %w", id, err)
		}
	}
	if err := c.HTTPClient.validate(); err != nil {
		return err
	}
	if err := c.Runtime.validate(c.File, c.stopBudget()); err != nil {
		return err
	}
	if err := c.validateAPI(); err != nil {
		return err
	}
	return c.CORS.validate()
}

func (c Config) LogSecrets() []string {
	var secrets []string
	for _, db := range c.Databases() {
		secrets = append(secrets, db.DSN)
		if p, ok := db.password(); ok {
			secrets = append(secrets, p)
		}
	}
	for _, r := range c.RedisServers() {
		secrets = append(secrets, r.Password)
	}
	return secrets
}

func validEnv(s string) bool {
	ok, _ := regexp.MatchString(`^[a-zA-Z0-9_-]+$`, s)
	return ok
}

func validAddr(s string, allowEmptyHost bool) bool {
	h, p, err := net.SplitHostPort(s)
	n, e := strconv.Atoi(p)
	return err == nil && (allowEmptyHost || h != "") && !strings.ContainsAny(h, " /\t\n") && e == nil && n > 0 && n <= 65535
}
