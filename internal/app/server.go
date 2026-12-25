package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"gozen.com/framework/internal/config"
)

type readiness struct {
	draining atomic.Bool
	timeout  time.Duration
	checks   []func(context.Context) error
}

func (r *readiness) check(ctx context.Context) error {
	if r.draining.Load() {
		return errors.New("draining")
	}
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	for _, ping := range r.checks {
		if err := ping(ctx); err != nil {
			return err
		}
	}
	if r.draining.Load() {
		return errors.New("draining")
	}
	return ctx.Err()
}

func newServer(c config.Server, h http.Handler) *http.Server {
	return &http.Server{Addr: c.Addr, Handler: h, ReadHeaderTimeout: c.ReadHeaderTimeout,
		ReadTimeout: c.ReadTimeout, WriteTimeout: c.WriteTimeout, IdleTimeout: c.IdleTimeout, MaxHeaderBytes: c.MaxHeaderBytes}
}

func runServer(ctx context.Context, srv *http.Server, ln net.Listener, ready *readiness, timeout time.Duration) error {
	done := make(chan error, 1)
	go func() {
		err := srv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		done <- err
	}()
	var serveErr error
	select {
	case serveErr = <-done:
		done = nil
	case <-ctx.Done():
	}
	ready.draining.Store(true)
	shutdown, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	err := srv.Shutdown(shutdown)
	if err != nil {
		err = errors.Join(err, srv.Close())
	}
	if done != nil {
		serveErr = <-done
	}
	return errors.Join(serveErr, err)
}
