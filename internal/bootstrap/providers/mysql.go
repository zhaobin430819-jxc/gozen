package providers

import (
	"context"
	"fmt"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/database"
	"log/slog"
	"maps"
	"slices"
)

func (r *Resources) databases(c config.Config, log *slog.Logger) []*Unit {
	var plan []*Unit
	dbs := c.Databases()
	for _, id := range slices.Sorted(maps.Keys(dbs)) {
		cfg := dbs[id]
		if !cfg.Enabled {
			continue
		}
		b := &Unit{ID: "mysql." + id, Required: cfg.Required}
		for _, reader := range cfg.Replicas {
			b.Dependencies = append(b.Dependencies, "mysql."+reader)
		}
		b.Init = func(ctx context.Context) error {
			db, err := database.NewPool(cfg, log)
			if err != nil {
				return err
			}
			var readers []*database.Database
			for _, key := range cfg.Replicas {
				readers = append(readers, r.db[key])
			}
			if err = db.UseReplicas(readers...); err != nil {
				db.Close()
				return err
			}
			if cfg.Required == nil || *cfg.Required {
				if err = db.Ping(ctx); err != nil {
					db.Close()
					return fmt.Errorf("MySQL ping failed (%T)", err)
				}
			}
			r.db[id] = db
			b.Ping = db.Ping
			b.Shutdown = func(context.Context) error { return db.Close() }
			return nil
		}
		plan = append(plan, b)
	}
	return plan
}
