package cache

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

type Stats struct{ Hits, Misses uint64 }

func (s Stats) HitRate() float64 {
	total := s.Hits + s.Misses
	if total == 0 {
		return 0
	}
	return float64(s.Hits) / float64(total)
}
func (c *Cache) Stats() Stats { return Stats{c.hits.Load(), c.misses.Load()} }
func (c *Cache) key(k string) string {
	if c.Namespace == "" {
		return k
	}
	return c.Namespace + ":" + k
}
func (c *Cache) Get(ctx context.Context, k string) ([]byte, error) {
	v, err := c.Store.Get(ctx, c.key(k))
	if err == nil {
		c.hits.Add(1)
	} else if errors.Is(err, ErrMiss) {
		c.misses.Add(1)
	}
	return v, err
}
func (c *Cache) Delete(ctx context.Context, k string) error { return c.Store.Delete(ctx, c.key(k)) }

type expiring interface {
	Remaining(context.Context, string) (time.Duration, error)
}

func (c *Cache) Remaining(ctx context.Context, k string) (time.Duration, error) {
	s, ok := c.Store.(expiring)
	if !ok {
		return 0, errors.New("TTL unsupported")
	}
	return s.Remaining(ctx, c.key(k))
}
func (c *Cache) Exists(ctx context.Context, k string) (bool, error) {
	_, err := c.Remaining(ctx, k)
	if errors.Is(err, ErrMiss) {
		return false, nil
	}
	return err == nil, err
}

// GetMany 只返回命中的键，后端错误与未命中分开处理。
func (c *Cache) GetMany(ctx context.Context, keys ...string) (map[string][]byte, error) {
	values := make(map[string][]byte, len(keys))
	if len(keys) == 0 {
		return values, nil
	}
	if batch, ok := c.Store.(interface {
		BatchGet(context.Context, []string) (map[string][]byte, error)
	}); ok {
		actual := make([]string, len(keys))
		for i, k := range keys {
			actual[i] = c.key(k)
		}
		found, err := batch.BatchGet(ctx, actual)
		if err != nil {
			return nil, err
		}
		for i, key := range actual {
			if v, ok := found[key]; ok {
				values[keys[i]] = v
				c.hits.Add(1)
			} else {
				c.misses.Add(1)
			}
		}
		return values, nil
	}
	for _, k := range keys {
		v, err := c.Get(ctx, k)
		if errors.Is(err, ErrMiss) {
			continue
		}
		if err != nil {
			return nil, err
		}
		values[k] = v
	}
	return values, nil
}
func (c *Cache) DeleteMany(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	if batch, ok := c.Store.(interface {
		BatchDelete(context.Context, []string) error
	}); ok {
		actual := make([]string, len(keys))
		for i, k := range keys {
			actual[i] = c.key(k)
		}
		return batch.BatchDelete(ctx, actual)
	}
	var err error
	for _, k := range keys {
		err = errors.Join(err, c.Delete(ctx, k))
	}
	return err
}

func Get[T any](ctx context.Context, c Store, key string) (T, error) {
	var value T
	data, err := c.Get(ctx, key)
	if err == nil {
		err = json.Unmarshal(data, &value)
	}
	return value, err
}
func Set[T any](ctx context.Context, c Store, key string, v T, ttl time.Duration) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.Set(ctx, key, data, ttl)
}
