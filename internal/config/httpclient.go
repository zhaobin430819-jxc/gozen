package config

import (
	"errors"
	"net/url"
	"time"
)

type HTTPClient struct {
	BaseURL                               string
	Timeout                               time.Duration
	MaxIdleConns, MaxIdlePerHost, Retries int
	MaxResponseBytes                      int64
}

func clientDefaults() map[string]any {
	return map[string]any{
		"httpClient.baseURL": "",
		"httpClient.timeout": "5s", "httpClient.maxIdleConns": 100, "httpClient.maxIdlePerHost": 10, "httpClient.retries": 0, "httpClient.maxResponseBytes": 4 << 20,
	}
}
func (c HTTPClient) validate() error {
	if c.BaseURL != "" {
		u, err := url.Parse(c.BaseURL)
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
			return errors.New("invalid httpClient.baseURL")
		}
	}
	if c.Timeout <= 0 || c.MaxIdleConns < 1 || c.MaxIdlePerHost < 1 || c.Retries < 0 || c.Retries > 5 || c.MaxResponseBytes < 1 || c.MaxResponseBytes > 1<<30 {
		return errors.New("invalid httpClient configuration")
	}
	return nil
}
