package config

import (
	"errors"
	"log/slog"
	"time"
)

type Log struct {
	Level, Format  string
	ReloadInterval time.Duration
}

func logDefaults() map[string]any {
	return map[string]any{
		"log.reloadInterval": time.Duration(0),
		"log.level":          "info",
		"log.format":         "auto",
	}
}

func (l *Log) resolveFormat(env string) {
	if l.Format == "auto" {
		l.Format = "json"
		if env == "local" {
			l.Format = "text"
		}
	}
}

func (l Log) validate() error {
	if l.ReloadInterval != 0 && l.ReloadInterval < time.Second {
		return errors.New("log.reloadInterval must be zero or at least 1s")
	}
	var level slog.Level
	if level.UnmarshalText([]byte(l.Level)) != nil {
		return errors.New("invalid log.level")
	}
	if l.Format != "text" && l.Format != "json" {
		return errors.New("log.format must be auto, text or json")
	}
	return nil
}
