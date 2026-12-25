package cache

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Remote 在回填本地缓存时提供剩余有效期。
type Remote interface {
	Store
	ReadTTL(context.Context, string) ([]byte, time.Duration, error)
}

type Multi struct {
	Publish func(context.Context, string) error
	Local   Store
	Remote  Remote
	locks   [64]sync.Mutex
}

// 同一个键的回填和写操作串行，避免旧值覆盖新值。
func (m *Multi) lock(key string) func() {
	var h uint32
	for i := 0; i < len(key); i++ {
		h = h*31 + uint32(key[i])
	}
	l := &m.locks[h%64]
	l.Lock()
	return l.Unlock
}
func (m *Multi) Get(ctx context.Context, k string) ([]byte, error) {
	defer m.lock(k)()
	v, err := m.Local.Get(ctx, k)
	if !errors.Is(err, ErrMiss) {
		return v, err
	}
	start := time.Now()
	v, ttl, err := m.Remote.ReadTTL(ctx, k)
	ttl -= time.Since(start)
	if err == nil && ttl > 0 {
		err = m.Local.Set(ctx, k, v, ttl)
	}
	return v, err
}
func (m *Multi) Set(ctx context.Context, k string, v []byte, ttl time.Duration) error {
	defer m.lock(k)()
	start := time.Now()
	if err := m.Remote.Set(ctx, k, v, ttl); err != nil {
		return err
	}
	err := m.Local.Set(context.WithoutCancel(ctx), k, v, ttl-time.Since(start))
	if m.Publish != nil {
		err = errors.Join(err, m.Publish(ctx, k))
	}
	return err
}
func (m *Multi) Delete(ctx context.Context, k string) error {
	defer m.lock(k)()
	if err := m.Remote.Delete(ctx, k); err != nil {
		return err
	}
	err := m.Local.Delete(context.WithoutCancel(ctx), k)
	if m.Publish != nil {
		err = errors.Join(err, m.Publish(ctx, k))
	}
	return err
}
func (m *Multi) Remaining(ctx context.Context, k string) (time.Duration, error) {
	if s, ok := m.Remote.(expiring); ok {
		return s.Remaining(ctx, k)
	}
	_, ttl, err := m.Remote.ReadTTL(ctx, k)
	return ttl, err
}
func (m *Multi) Invalidate(ctx context.Context, key string) {
	defer m.lock(key)()
	_ = m.Local.Delete(ctx, key)
}
