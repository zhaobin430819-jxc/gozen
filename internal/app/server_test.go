package app

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"gozen.com/framework/internal/config"
)

func TestShutdownDrainsInFlight(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started, release := make(chan struct{}), make(chan struct{})
	ready := &readiness{timeout: time.Second}
	srv := newServer(config.Server{}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-release:
			io.WriteString(w, "done")
		case <-r.Context().Done():
		}
	}))
	drained := make(chan struct{})
	srv.RegisterOnShutdown(func() { close(drained) })
	exited := make(chan error, 1)
	go func() { exited <- runServer(ctx, srv, ln, ready, 3*time.Second) }()
	result := make(chan string, 1)
	go func() {
		client := http.Client{Timeout: 4 * time.Second}
		resp, err := client.Get("http://" + ln.Addr().String())
		if err != nil {
			result <- err.Error()
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		result <- string(b)
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("request did not start")
	}
	cancel()
	select {
	case <-drained:
	case <-time.After(time.Second):
		t.Fatal("shutdown never started")
	}
	if ready.check(t.Context()) == nil {
		t.Fatal("still ready")
	}
	select {
	case <-exited:
		t.Fatal("exited with request in flight")
	default:
	}
	close(release)
	if got := <-result; got != "done" {
		t.Fatal(got)
	}
	if err := <-exited; err != nil {
		t.Fatal(err)
	}
}

func TestReadinessDeadline(t *testing.T) {
	r := &readiness{timeout: 20 * time.Millisecond, checks: []func(context.Context) error{
		func(ctx context.Context) error { return nil },
		func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() },
	}}
	if !errors.Is(r.check(t.Context()), context.DeadlineExceeded) {
		t.Fatal("expected timeout")
	}
}
