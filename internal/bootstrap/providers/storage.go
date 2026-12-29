package providers

import (
	"context"
	"path/filepath"

	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/storage"
)

func (r *Resources) storage(name string, c config.Config) *Unit {
	unit := &Unit{ID: "storage"}
	unit.Init = func(ctx context.Context) error {
		root := c.Storage.Root
		if !filepath.IsAbs(root) {
			root = filepath.Join(filepath.Dir(c.File), root)
		}
		local, err := storage.Open(root, c.Env, name, c.Storage.MaxBytes)
		if err != nil {
			return err
		}
		r.Storage = local
		unit.Shutdown = func(context.Context) error { return local.Close() }
		return nil
	}
	return unit
}
