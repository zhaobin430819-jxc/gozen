package cache

import (
	"context"
	"errors"
	"time"
)

// 只有在途回源占用记录。多个 Cache 共用同一 Multi 时共享当前键的标记。
type pendingLoad struct{ users int }

func (m *Multi) trackLoad(key string) (*pendingLoad, func()) {
	m.localMu.Lock()
	defer m.localMu.Unlock()
	if m.loads == nil {
		m.loads = make(map[string]*pendingLoad)
	}
	p := m.loads[key]
	if p == nil {
		p = &pendingLoad{}
		m.loads[key] = p
	}
	p.users++
	return p, func() {
		m.localMu.Lock()
		defer m.localMu.Unlock()
		p.users--
		if p.users == 0 && m.loads[key] == p {
			delete(m.loads, key)
		}
	}
}

func (m *Multi) cancelLoad(key string) {
	m.localMu.Lock()
	defer m.localMu.Unlock()
	delete(m.loads, key)
}

func (m *Multi) getOrLoad(ctx context.Context, key string, load func(context.Context) ([]byte, error), ttl time.Duration) ([]byte, error) {
	pending, release := m.trackLoad(key)
	defer release()
	if v, err := m.Get(ctx, key); !errors.Is(err, ErrMiss) {
		return v, err
	}

	// 业务回源期间不持有锁，同键写入和失效可以正常进行。
	v, err := load(ctx)
	if err != nil {
		return nil, err
	}
	defer m.lock(key)()
	m.localMu.Lock()
	valid := m.loads[key] == pending
	generation := m.subscriptions.Load()
	m.localMu.Unlock()
	if !valid {
		// 失效或重连后只重新读取，键已删除时返回 ErrMiss，禁止复活旧数据。
		return m.get(ctx, key)
	}

	expires := time.Now().Add(ttl)
	if remote, ok := m.Remote.(conditionalStore); ok {
		inserted, err := remote.SetIfAbsent(ctx, key, v, ttl)
		if err != nil {
			return nil, err
		}
		if !inserted {
			return m.get(ctx, key)
		}
	} else {
		// 兼容未提供条件写入的自定义后端，仅能在写前复查。
		if current, err := m.get(ctx, key); !errors.Is(err, ErrMiss) {
			return current, err
		}
		if generation != m.subscriptions.Load() {
			return m.get(ctx, key)
		}
		if err := m.Remote.Set(ctx, key, v, ttl); err != nil {
			return nil, err
		}
	}
	m.cancelLoad(key)
	err = m.fillLocal(context.WithoutCancel(ctx), key, v, expires, generation)
	return v, m.notify(ctx, key, err)
}
