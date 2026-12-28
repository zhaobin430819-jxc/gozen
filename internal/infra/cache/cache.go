package cache

import (
	"bytes"
	"container/list"
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
)

var ErrMiss = errors.New("cache miss")

type Store interface {
	Get(context.Context, string) ([]byte, error)
	Set(context.Context, string, []byte, time.Duration) error
	Delete(context.Context, string) error
}

type Cache struct {
	Store
	TTL, Jitter  time.Duration
	Namespace    string
	hits, misses atomic.Uint64
	group        singleflight.Group
}

func (c *Cache) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return c.Store.Set(ctx, c.key(key), value, c.expiration(ttl))
}

func (c *Cache) expiration(ttl time.Duration) time.Duration {
	if ttl <= 0 {
		ttl = c.TTL
	}
	if c.Jitter > 0 && ttl > 0 {
		ttl -= time.Duration(rand.Int64N(int64(min(ttl, c.Jitter))))
	}
	return ttl
}

// 条件写入由存储端原子执行，避免覆盖其他调用方刚写入的值。
type conditionalStore interface {
	SetIfAbsent(context.Context, string, []byte, time.Duration) (bool, error)
}

// GetOrLoad 仅在未命中时回源，同一进程中并发请求共享首次加载结果。
func (c *Cache) GetOrLoad(ctx context.Context, key string, load func(context.Context) ([]byte, error)) ([]byte, error) {
	if v, err := c.Get(ctx, key); !errors.Is(err, ErrMiss) {
		return v, err
	}
	ch := c.group.DoChan(key, func() (out any, err error) {
		// 回源运行在独立协程中，避免异常越过请求恢复中间件。
		defer func() {
			if recover() != nil {
				out = nil
				err = errors.New("cache loader panic")
			}
		}()
		k := c.key(key)
		if multi, ok := c.Store.(*Multi); ok {
			return multi.getOrLoad(ctx, k, load, c.expiration(c.TTL))
		}
		if v, err := c.Store.Get(ctx, k); !errors.Is(err, ErrMiss) {
			return v, err
		}
		v, err := load(ctx)
		if err != nil {
			return nil, err
		}
		if store, ok := c.Store.(conditionalStore); ok {
			inserted, err := store.SetIfAbsent(ctx, k, v, c.expiration(c.TTL))
			if err != nil || inserted {
				return v, err
			}
			return c.Store.Get(ctx, k)
		}
		return v, c.Set(ctx, key, v, c.TTL)
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result := <-ch:
		if result.Err != nil {
			return nil, result.Err
		}
		return bytes.Clone(result.Val.([]byte)), nil
	}
}

type entry struct {
	key     string
	value   []byte
	expires time.Time
}
type Memory struct {
	mu    sync.Mutex
	max   int
	order list.List
	index map[string]*list.Element
}

func NewMemory(max int) *Memory { return &Memory{max: max, index: make(map[string]*list.Element)} }
func (m *Memory) remove(e *list.Element) {
	if e != nil {
		delete(m.index, e.Value.(entry).key)
		m.order.Remove(e)
	}
}
func (m *Memory) Get(ctx context.Context, key string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.index[key]
	if e == nil {
		return nil, ErrMiss
	}
	item := e.Value.(entry)
	if !time.Now().Before(item.expires) {
		m.remove(e)
		return nil, ErrMiss
	}
	m.order.MoveToFront(e)
	return bytes.Clone(item.value), nil
}
func (m *Memory) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	_, err := m.set(ctx, key, value, ttl, false)
	return err
}

func (m *Memory) SetIfAbsent(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error) {
	return m.set(ctx, key, value, ttl, true)
}

func (m *Memory) set(ctx context.Context, key string, value []byte, ttl time.Duration, onlyAbsent bool) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := m.index[key]; onlyAbsent && e != nil && time.Now().Before(e.Value.(entry).expires) {
		return false, nil
	}
	m.remove(m.index[key])
	m.index[key] = m.order.PushFront(entry{key, bytes.Clone(value), time.Now().Add(ttl)})
	if m.order.Len() > m.max {
		m.remove(m.order.Back())
	}
	return true, nil
}
func (m *Memory) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.remove(m.index[key])
	return nil
}

func (m *Memory) Remaining(ctx context.Context, k string) (time.Duration, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := m.index[k]; e != nil {
		if ttl := time.Until(e.Value.(entry).expires); ttl > 0 {
			return ttl, nil
		}
		m.remove(e)
	}
	return 0, ErrMiss
}
func (m *Memory) Clear() {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.index)
	m.order.Init()
}
