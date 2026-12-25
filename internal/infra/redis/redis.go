package redis

import (
	"context"
	"fmt"

	"github.com/eko/gocache/lib/v4/cache"
	"github.com/eko/gocache/lib/v4/store"
	redisstore "github.com/eko/gocache/store/redis/v4"
	redis "github.com/redis/go-redis/v9"
	"gozen.com/framework/internal/config"
)

type Client struct {
	client *redis.Client
	Cache  *cache.Cache[string]
}

func New(ctx context.Context, c config.Redis, cc config.Cache) (*Client, error) {
	client, err := NewPool(c, cc)
	if err != nil {
		return nil, err
	}
	if err = client.Ping(ctx); err != nil {
		client.Close()
		return nil, fmt.Errorf("Redis ping failed (%T)", err)
	}
	return client, nil
}

// NewPool 创建连接池，首次连接由调用方触发。
func NewPool(c config.Redis, cc config.Cache) (*Client, error) {
	client := redis.NewClient(&redis.Options{
		Addr: c.Addr, Username: c.Username, Password: c.Password, DB: c.DB, PoolSize: c.PoolSize,
		DialTimeout: c.Timeout, ReadTimeout: c.Timeout, WriteTimeout: c.Timeout, ContextTimeoutEnabled: true,
		MaxRetries: -1,
	})
	client.AddHook(hook{})

	backend := redisstore.NewRedis(client, store.WithExpiration(cc.TTL))
	return &Client{client, cache.New[string](backend)}, nil
}

func (c *Client) Ping(ctx context.Context) error { return c.client.Ping(ctx).Err() }

// Close 关闭共享的 Redis 客户端，缓存管理器无需单独释放资源。
func (c *Client) Close() error { return c.client.Close() }

func (c *Client) PoolStats() *redis.PoolStats { return c.client.PoolStats() }
