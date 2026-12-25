package providers

import (
	"context"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/httpclient"
	"log/slog"
	"maps"
	"slices"
)

func (r *Resources) httpClients(c config.Config, log *slog.Logger) []*Unit {
	clients := map[string]config.HTTPClient{"default": c.HTTPClient}
	maps.Copy(clients, c.HTTPClientInstances)
	var plan []*Unit
	for _, id := range slices.Sorted(maps.Keys(clients)) {
		b := &Unit{ID: "httpclient"}
		if id != "default" {
			b.ID += "." + id
		}
		b.Init = func(context.Context) error {
			client := httpclient.New(clients[id], log)
			r.clients[id] = client
			if id == "default" {
				r.HTTPClient = client
			}
			b.Shutdown = func(context.Context) error { return client.Close() }
			return nil
		}
		plan = append(plan, b)
	}
	return plan
}
