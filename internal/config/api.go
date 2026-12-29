package config

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"time"
)

// APIState 仅供会话、限流与幂等使用，不受普通缓存淘汰和抖动策略影响。
type APIState struct {
	Driver, Instance, Namespace string
	MaxEntries                  int
}

var cookieNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

type Session struct {
	CookieName                    string
	Enabled, RequireLogin, Secure bool
	TTL                           time.Duration
}

// SessionCookieName 保持同一项目的副本使用相同名称，避免同域不同端口的项目共用 Cookie。
func (c Config) SessionCookieName(name string) string {
	if c.Session.CookieName != "" {
		return c.Session.CookieName
	}
	project := c.APIState.Namespace
	if project == "" {
		// 独立项目的包路径由生成器按 Go 模块路径重写。
		project = reflect.TypeFor[Config]().PkgPath()
	}
	sum := sha256.Sum256([]byte(project))
	return fmt.Sprintf("gozen_%s_%s_%x", name, c.Env, sum[:8])
}

type RateLimit struct {
	Enabled bool
	Limit   int
	Window  time.Duration
}

type Idempotency struct {
	Enabled, RequireKey bool
	TTL                 time.Duration
}

func (i Idempotency) Applies(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return i.Enabled
	}
	return false
}

type Storage struct {
	Enabled  bool
	Root     string
	MaxBytes int64
}

func apiDefaults() map[string]any {
	return map[string]any{
		"apiState.driver": "memory", "apiState.instance": "default",
		"apiState.namespace": "", "apiState.maxEntries": 10000,
		"session.enabled": false, "session.requireLogin": false,
		"session.cookieName": "", "session.secure": true, "session.ttl": "30m",
		"rateLimit.enabled": false, "rateLimit.limit": 60, "rateLimit.window": "1m",
		"idempotency.enabled": false, "idempotency.requireKey": true, "idempotency.ttl": "5m",
		"storage.enabled": false, "storage.root": "", "storage.maxBytes": 8 << 20,
	}
}

func (c Config) UsesAPIState() bool {
	return c.Session.Enabled || c.RateLimit.Enabled || c.Idempotency.Enabled
}

func (c Config) validateAPI() error {
	if c.Storage.Enabled && strings.ToLower(c.Env) != c.Env {
		return errors.New("storage requires a lowercase env")
	}
	if c.Session.Enabled && c.Session.CookieName != "" && !cookieNamePattern.MatchString(c.Session.CookieName) {
		return errors.New("invalid session.cookieName")
	}
	if c.Storage.Enabled && (strings.TrimSpace(c.Storage.Root) == "" || c.Storage.MaxBytes < 1 || c.Storage.MaxBytes > 1<<30) {
		return errors.New("storage requires root and maxBytes in 1..1073741824")
	}
	if !c.UsesAPIState() {
		return nil
	}
	switch c.APIState.Driver {
	case "memory":
		if c.APIState.MaxEntries < 1 {
			return errors.New("apiState.maxEntries must be positive")
		}
	case "redis":
		if !validEnv(c.APIState.Namespace) || len(c.APIState.Namespace) > 64 || !c.RedisServers()[c.APIState.Instance].Enabled {
			return errors.New("apiState requires a namespace and an enabled redis instance")
		}
	default:
		return errors.New("invalid apiState.driver")
	}
	if c.Session.Enabled && (c.Session.TTL < time.Second || c.Session.TTL%time.Second != 0) {
		return errors.New("session.ttl must be a positive whole number of seconds")
	}
	if c.RateLimit.Enabled && (c.RateLimit.Limit < 1 || c.RateLimit.Limit > 1_000_000_000 || c.RateLimit.Window < time.Millisecond || c.RateLimit.Window%time.Millisecond != 0) {
		return errors.New("rateLimit requires limit in 1..1000000000 and a positive window in whole milliseconds")
	}
	if c.Idempotency.Enabled && (c.Idempotency.TTL < c.Server.RequestTimeout || c.Idempotency.TTL%time.Millisecond != 0) {
		return errors.New("idempotency.ttl must cover server.requestTimeout and use whole milliseconds")
	}
	return nil
}
