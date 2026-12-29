package app

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"

	"github.com/gin-gonic/gin"
	"gozen.com/framework/internal/bootstrap"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/clock"
	"gozen.com/framework/internal/infra/logger"
	"gozen.com/framework/internal/pkg/buildinfo"
	"gozen.com/framework/internal/pkg/httpkit"
	"gozen.com/framework/internal/pkg/openapi"
	"gozen.com/framework/internal/pkg/response"
	"gozen.com/framework/internal/pkg/validator"
)

type routerFactory func(*bootstrap.Dependencies) *gin.Engine

type Application struct {
	name       string
	opts       config.Options
	Config     config.Config
	API        []gin.HandlerFunc
	Validation []validator.Option
	Providers  []bootstrap.Provider
	Components []bootstrap.Factory
	router     routerFactory
}

func newApplication(name string, opts config.Options, router routerFactory) (*Application, error) {
	cfg, err := config.Load(name, opts)
	if err != nil {
		return nil, err
	}
	opts.File = cfg.File
	return &Application{name: name, opts: opts, Config: cfg, router: router}, nil
}

func (a *Application) Serve(ctx context.Context, listening func() error) (err error) {
	c := a.Config
	var level slog.LevelVar
	log := logger.NewWithLevel(c.Log, os.Stdout, &level, c.LogSecrets()...).With("service", a.name, "env", c.Env, "version", buildinfo.Version)
	defer func() {
		log.Info("server stopped")
		if info, e := os.Stdout.Stat(); e == nil && info.Mode().IsRegular() {
			err = errors.Join(err, os.Stdout.Sync())
		}
	}()
	startup, cancel := context.WithTimeout(ctx, c.Server.StartupTimeout)
	defer cancel()
	resources, err := bootstrap.OpenWithProviders(startup, a.name, c, log, a.Providers, a.Components...)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, resources.Close()) }()
	ready := &readiness{timeout: c.Server.ProbeTimeout, checks: []func(context.Context) error{resources.Check}}
	v, err := validator.New(a.Validation...)
	if err != nil {
		return err
	}
	deps := &bootstrap.Dependencies{
		Logger:    log,
		Server:    c.Server,
		CORS:      c.CORS,
		Resources: resources,
		Observers: resources.Observers(),
		HTTP:      httpkit.NewHandler(response.New(clock.New(), log), v, ready.check),
	}
	if c.Docs.Enabled {
		deps.HTTP.Docs = openapi.New()
	}
	if err := deps.ConfigureAPI(a.name, c, a.API); err != nil {
		return err
	}
	router := a.router(deps)
	if c.Docs.Enabled {
		deps.HTTP.Docs.Mount(router, a.name)
	}
	srv := newServer(c.Server, router)
	srv.ErrorLog = slog.NewLogLogger(log.Handler(), slog.LevelError)
	ln, err := (&net.ListenConfig{}).Listen(startup, "tcp", srv.Addr)
	if err != nil {
		return err
	}
	if err = startup.Err(); err != nil {
		ln.Close()
		return err
	}
	cancel()
	if err = listening(); err != nil {
		ln.Close()
		return err
	}
	log.Info("listening", "addr", ln.Addr().String(), "env", c.Env, "config", c.File)
	if c.Log.ReloadInterval > 0 {
		// 更新记录独立于业务日志阈值，调高阈值后仍能看到变更。
		audit := logger.New(config.Log{Level: "info", Format: c.Log.Format}, os.Stdout, c.LogSecrets()...).With("service", a.name, "env", c.Env)
		stop := a.watchLog(ctx, &level, audit)
		defer stop()
	}
	return runServer(ctx, srv, ln, ready, c.Server.ShutdownTimeout)
}
