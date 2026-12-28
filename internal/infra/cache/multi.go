package cache

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// Remote 在回填本地缓存时提供剩余有效期。
type Remote interface {
	Store
	ReadTTL(context.Context, string) ([]byte, time.Duration, error)
}

type Multi struct {
	Publish                      func(context.Context, string) error
	Local                        Store
	Remote                       Remote
	locks                        [64]sync.Mutex
	publishErrors, subscriptions atomic.Uint64
	localMu                      sync.Mutex
	loads                        map[string]*pendingLoad
}

// Subscribed 只与本地写入互斥，绝不等待持有分片锁的网络请求。
func (m *Multi) Subscribed() {
	m.localMu.Lock()
	defer m.localMu.Unlock()
	clear(m.loads)
	if local, ok := m.Local.(interface{ Clear() }); ok {
		local.Clear()
	}
	m.subscriptions.Add(1)
}

// Reconnects 只统计首次成功订阅之后的重新订阅。
func (m *Multi) Reconnects() uint64 {
	return max(1, m.subscriptions.Load()) - 1
}

func (m *Multi) PublishErrors() uint64 { return m.publishErrors.Load() }

func (m *Multi) notify(ctx context.Context, key string, localErr error) error {
	if m.Publish == nil {
		return localErr
	}
	err := m.Publish(ctx, key)
	if err != nil {
		m.publishErrors.Add(1)
	}
	return errors.Join(localErr, err)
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
	return m.get(ctx, k)
}

// 调用方已持有该键的分片锁。
func (m *Multi) get(ctx context.Context, k string) ([]byte, error) {
	v, err := m.Local.Get(ctx, k)
	if !errors.Is(err, ErrMiss) {
		return v, err
	}
	generation := m.subscriptions.Load()
	start := time.Now()
	v, ttl, err := m.Remote.ReadTTL(ctx, k)
	if err == nil && ttl > 0 {
		err = m.fillLocal(ctx, k, v, start.Add(ttl), generation)
	}
	return v, err
}

// 检查代次和本地写入必须位于同一临界区，避免清空后旧请求重新填入旧值。
func (m *Multi) fillLocal(ctx context.Context, k string, v []byte, expires time.Time, generation uint64) error {
	m.localMu.Lock()
	defer m.localMu.Unlock()
	if generation != m.subscriptions.Load() {
		return nil
	}
	ttl := time.Until(expires)
	if ttl <= 0 {
		return m.Local.Delete(ctx, k)
	}
	return m.Local.Set(ctx, k, v, ttl)
}

func (m *Multi) Set(ctx context.Context, k string, v []byte, ttl time.Duration) error {
	defer m.lock(k)()
	generation := m.subscriptions.Load()
	expires := time.Now().Add(ttl)
	if err := m.Remote.Set(ctx, k, v, ttl); err != nil {
		return err
	}
	m.cancelLoad(k)
	err := m.fillLocal(context.WithoutCancel(ctx), k, v, expires, generation)
	return m.notify(ctx, k, err)
}
func (m *Multi) Delete(ctx context.Context, k string) error {
	defer m.lock(k)()
	if err := m.Remote.Delete(ctx, k); err != nil {
		return err
	}
	m.cancelLoad(k)
	err := m.Local.Delete(context.WithoutCancel(ctx), k)
	return m.notify(ctx, k, err)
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
	m.cancelLoad(key)
	_ = m.Local.Delete(ctx, key)
}
