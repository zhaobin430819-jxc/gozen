package config

import (
	"errors"
	"log/slog"
)

type Log struct{ Level, Format string }

func logDefaults() map[string]any {
	return map[string]any{
		"log.level":  "info",
		"log.format": "auto",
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
	var level slog.Level
	if level.UnmarshalText([]byte(l.Level)) != nil {
		return errors.New("invalid log.level")
	}
	if l.Format != "text" && l.Format != "json" {
		return errors.New("log.format must be auto, text or json")
	}
	return nil
}
