package config

import (
	"errors"
	"fmt"
	"regexp"
	"time"
)

type Server struct {
	RequestTimeout                                            time.Duration
	MaxBodyBytes                                              int64
	Addr, Prefix                                              string
	ReadHeaderTimeout, ReadTimeout, WriteTimeout, IdleTimeout time.Duration
	ShutdownTimeout, StartupTimeout, ProbeTimeout             time.Duration
	MaxHeaderBytes                                            int
}

func serverDefaults(name string) map[string]any {
	addr, prefix := "127.0.0.1:8080", "/api/web/v1"
	if name == "app_bff" {
		addr, prefix = "127.0.0.1:8081", "/api/app/v1"
	}
	return map[string]any{
		"server.requestTimeout":    "10s",
		"server.maxBodyBytes":      2 << 20,
		"server.addr":              addr,
		"server.prefix":            prefix,
		"server.readHeaderTimeout": "5s",
		"server.readTimeout":       "15s",
		"server.writeTimeout":      "15s",
		"server.idleTimeout":       "60s",
		"server.maxHeaderBytes":    1 << 20,
		"server.shutdownTimeout":   "12s",
		"server.startupTimeout":    "15s",
		"server.probeTimeout":      "2s",
	}
}

func (s Server) validate() error {
	if !validAddr(s.Addr, true) {
		return errors.New("server.addr must be host:port")
	}
	if ok, _ := regexp.MatchString(`^(/[A-Za-z0-9_-]+)+$`, s.Prefix); !ok {
		return errors.New("invalid server.prefix")
	}
	for k, v := range map[string]time.Duration{
		"server.readHeaderTimeout": s.ReadHeaderTimeout,
		"server.readTimeout":       s.ReadTimeout,
		"server.writeTimeout":      s.WriteTimeout,
		"server.idleTimeout":       s.IdleTimeout,
		"server.startupTimeout":    s.StartupTimeout,
		"server.shutdownTimeout":   s.ShutdownTimeout,
		"server.probeTimeout":      s.ProbeTimeout,
		"server.requestTimeout":    s.RequestTimeout,
	} {
		if v <= 0 {
			return fmt.Errorf("%s must be positive", k)
		}
	}
	if s.MaxBodyBytes <= 0 {
		return errors.New("server.maxBodyBytes must be positive")
	}
	if s.MaxHeaderBytes < 1024 || s.MaxHeaderBytes > 16<<20 {
		return errors.New("server.maxHeaderBytes must be 1024..16777216")
	}
	return nil
}
