package redis

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
	"gozen.com/framework/internal/infra/cache"
)

func (c *Client) Get(ctx context.Context, key string) ([]byte, error) {
	v, err := c.client.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, cache.ErrMiss
	}
	return v, err
}
func (c *Client) Set(ctx context.Context, key string, v []byte, ttl time.Duration) error {
	return c.client.Set(ctx, key, v, ttl).Err()
}
func (c *Client) SetIfAbsent(ctx context.Context, key string, v []byte, ttl time.Duration) (bool, error) {
	return c.client.SetNX(ctx, key, v, ttl).Result()
}
func (c *Client) Delete(ctx context.Context, key string) error { return c.client.Del(ctx, key).Err() }
func (c *Client) ReadTTL(ctx context.Context, key string) ([]byte, time.Duration, error) {
	p := c.client.TxPipeline()
	v := p.Get(ctx, key)
	ttl := p.PTTL(ctx, key)
	_, err := p.Exec(ctx)
	if errors.Is(err, redis.Nil) {
		return nil, 0, cache.ErrMiss
	}
	if err != nil {
		return nil, 0, err
	}
	b, err := v.Bytes()
	return b, ttl.Val(), err
}
func (c *Client) Remaining(ctx context.Context, k string) (time.Duration, error) {
	ttl, err := c.client.PTTL(ctx, k).Result()
	if ttl == -2 && err == nil {
		return 0, cache.ErrMiss
	}
	return ttl, err
}
func (c *Client) BatchGet(ctx context.Context, keys []string) (map[string][]byte, error) {
	data, err := c.client.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, err
	}
	result := map[string][]byte{}
	for i, v := range data {
		if s, ok := v.(string); ok {
			result[keys[i]] = []byte(s)
		}
	}
	return result, nil
}
func (c *Client) BatchDelete(ctx context.Context, keys []string) error {
	return c.client.Del(ctx, keys...).Err()
}
