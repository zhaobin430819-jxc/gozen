package cache

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestMemory(t *testing.T) {
	c := Cache{Store: NewMemory(1), TTL: time.Minute}
	ctx := t.Context()
	var calls atomic.Int32
	var wg sync.WaitGroup
	for range 30 {
		wg.Go(func() {
			v, err := c.GetOrLoad(ctx, "k", func(context.Context) ([]byte, error) { calls.Add(1); return []byte("x"), nil })
			if err != nil || string(v) != "x" {
				t.Error(err)
				return
			}
			v[0] = 'y'
		})
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
	c.Set(ctx, "b", nil, time.Nanosecond)
	if _, err := c.Get(ctx, "k"); !errors.Is(err, ErrMiss) {
		t.Fatal("未淘汰")
	}
	if _, err := c.Get(ctx, "b"); !errors.Is(err, ErrMiss) {
		t.Fatal("未过期")
	}
	if _, err := c.GetOrLoad(ctx, "panic", func(context.Context) ([]byte, error) { panic("bad") }); err == nil {
		t.Fatal("回源错误未处理")
	}
}

type remote struct{ *Memory }

func (r remote) ReadTTL(ctx context.Context, key string) ([]byte, time.Duration, error) {
	v, err := r.Get(ctx, key)
	return v, time.Minute, err
}

func TestMulti(t *testing.T) {
	ctx := t.Context()
	m := Multi{Local: NewMemory(1), Remote: remote{NewMemory(1)}}
	m.Remote.Set(ctx, "k", []byte("remote"), time.Minute)
	if v, err := m.Get(ctx, "k"); err != nil || string(v) != "remote" {
		t.Fatal(err)
	}
	if _, err := m.Local.Get(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get(ctx, "k"); !errors.Is(err, ErrMiss) {
		t.Fatal(err)
	}
}
func TestOperations(t *testing.T) {
	ctx := t.Context()
	store := NewMemory(10)
	c := &Cache{Store: store, Namespace: "demo", TTL: time.Minute, Jitter: time.Second}
	type user struct{ ID int }
	if err := Set(ctx, c, "a", user{42}, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, "demo:a"); err != nil {
		t.Fatal(err)
	}
	if v, err := Get[user](ctx, c, "a"); err != nil || v.ID != 42 {
		t.Fatal(v, err)
	}
	if ttl, err := c.Remaining(ctx, "a"); err != nil || ttl > time.Minute || ttl < 58*time.Second {
		t.Fatal(ttl, err)
	}
	if err := c.Set(ctx, "b", []byte("b"), 0); err != nil {
		t.Fatal(err)
	}
	v, err := c.GetMany(ctx, "a", "b", "missing")
	if err != nil || len(v) != 2 || c.Stats().HitRate() != 0.75 {
		t.Fatal(err, v, c.Stats())
	}
	if err = c.DeleteMany(ctx, "a", "b"); err != nil {
		t.Fatal(err)
	}
	if ok, err := c.Exists(ctx, "a"); ok || err != nil {
		t.Fatal(ok, err)
	}
}
