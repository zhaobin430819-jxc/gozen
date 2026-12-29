package apistate

import (
	"context"
	"errors"
	"testing"
	"time"

	"gozen.com/framework/internal/infra/cache"
)

func TestExpiryCapacityAndOwnership(t *testing.T) {
	ctx := t.Context()
	m := NewMemory(2)
	now := time.Now()
	m.now = func() time.Time { return now }
	claim := func(owner string) {
		t.Helper()
		if ok, err := m.SetIfAbsent(ctx, "write", []byte(owner), time.Second); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	take := func(want time.Duration) {
		t.Helper()
		if wait, err := m.Take(ctx, "ip", 1, 2*time.Second); err != nil || wait != want {
			t.Fatal(wait, err)
		}
	}
	take(0)
	claim("first")
	if _, err := m.SetIfAbsent(ctx, "other", nil, time.Minute); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
	if ok, err := m.SetIfAbsent(ctx, "write", nil, time.Minute); ok || err != nil {
		t.Fatal(ok, err)
	}
	now = now.Add(time.Second)
	take(time.Second)
	if _, err := m.Get(ctx, "write"); !errors.Is(err, cache.ErrMiss) {
		t.Fatal(err)
	}
	claim("next")
	if err := m.DeleteIfEqual(ctx, "write", []byte("first")); err != nil {
		t.Fatal(err)
	}
	if v, err := m.Get(ctx, "write"); err != nil || string(v) != "next" {
		t.Fatal(string(v), err)
	}
	if err := m.DeleteIfEqual(ctx, "write", []byte("next")); err != nil || len(m.queue) != 1 {
		t.Fatal(err)
	}
	now = now.Add(time.Second)
	take(0)
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := m.Take(stopped, "ip", 1, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if ok, err := m.SetIfAbsent(stopped, "key", nil, time.Second); ok || !errors.Is(err, context.Canceled) {
		t.Fatal(ok, err)
	}
}
