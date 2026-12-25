package config

import "errors"

type Telemetry struct {
	MetricsAddr string
	Tracing     bool
}

func telemetryDefaults() map[string]any {
	return map[string]any{
		"telemetry.metricsAddr": "",
		"telemetry.tracing":     false,
	}
}

func (t Telemetry) validate(serverAddr string) error {
	if t.MetricsAddr != "" && (!validAddr(t.MetricsAddr, false) || t.MetricsAddr == serverAddr) {
		return errors.New("invalid telemetry.metricsAddr")
	}
	return nil
}
