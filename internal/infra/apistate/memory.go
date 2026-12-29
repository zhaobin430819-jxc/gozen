// apistate 包为业务中间件提供有界、到期前不淘汰的本地状态。
package apistate

import (
	"container/heap"
	"context"
	"errors"
	"sync"
	"time"

	"gozen.com/framework/internal/infra/cache"
)

var ErrFull = errors.New("API state capacity reached")

type entry struct {
	key, value   string
	count, index int
	until        time.Time
}

// 按过期时间回收，主动注销也同步移除索引，避免大量短会话留下过期节点。
type expirations []*entry

func (q expirations) Len() int           { return len(q) }
func (q expirations) Less(i, j int) bool { return q[i].until.Before(q[j].until) }
func (q expirations) Swap(i, j int) {
	q[i], q[j] = q[j], q[i]
	q[i].index, q[j].index = i, j
}
func (q *expirations) Push(v any) {
	e := v.(*entry)
	e.index = len(*q)
	*q = append(*q, e)
}
func (q *expirations) Pop() any {
	last := len(*q) - 1
	e := (*q)[last]
	(*q)[last] = nil
	*q = (*q)[:last]
	return e
}

type Memory struct {
	mu    sync.Mutex
	max   int
	items map[string]*entry
	queue expirations
	now   func() time.Time
}

func NewMemory(max int) *Memory {
	return &Memory{max: max, items: make(map[string]*entry), now: time.Now}
}

func (m *Memory) expire() time.Time {
	now := m.now()
	for len(m.queue) > 0 && !now.Before(m.queue[0].until) {
		delete(m.items, heap.Pop(&m.queue).(*entry).key)
	}
	return now
}

func (m *Memory) insert(e *entry) error {
	if len(m.items) >= m.max {
		return ErrFull
	}
	m.items[e.key] = e
	heap.Push(&m.queue, e)
	return nil
}

func (m *Memory) Get(ctx context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.expire()
	e := m.items[key]
	if e == nil {
		return nil, cache.ErrMiss
	}
	return []byte(e.value), nil
}

func (m *Memory) SetIfAbsent(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	now := m.expire()
	if m.items[key] != nil {
		return false, nil
	}
	err := m.insert(&entry{key: key, value: string(value), until: now.Add(ttl)})
	return err == nil, err
}

func (m *Memory) DeleteIfEqual(ctx context.Context, key string, value []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	m.expire()
	if e := m.items[key]; e != nil && e.value == string(value) {
		heap.Remove(&m.queue, e.index)
		delete(m.items, key)
	}
	return nil
}

// Take 在首次请求时启动固定窗口，拒绝的请求不会延长窗口。
func (m *Memory) Take(ctx context.Context, key string, limit int, window time.Duration) (time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	now := m.expire()
	e := m.items[key]
	if e == nil {
		return 0, m.insert(&entry{key: key, count: 1, until: now.Add(window)})
	}
	if e.count >= limit {
		return e.until.Sub(now), nil
	}
	e.count++
	return 0, nil
}
