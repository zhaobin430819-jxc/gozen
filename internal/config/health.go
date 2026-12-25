package config

import "time"

type Health struct {
	Interval, Timeout, CloseTimeout time.Duration
}

func healthDefaults() map[string]any {
	return map[string]any{"health.interval": "5s", "health.timeout": "2s", "health.closeTimeout": "2s"}
}
