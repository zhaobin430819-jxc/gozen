package redis

import (
	"context"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"gozen.com/framework/internal/infra/cache"
	"strings"
	"time"
)

// Invalidate 通过独立订阅连接接收其他进程的失效通知，重连时清空本地副本。
func (c *Client) Invalidate(ctx context.Context, channel string, m *cache.Multi, required bool) (func(context.Context) error, error) {
	sender := uuid.NewString() + ":"
	sub := c.client.Subscribe(ctx)
	if required {
		if err := sub.Subscribe(ctx, channel); err != nil {
			sub.Close()
			return nil, err
		}
		if _, err := sub.ReceiveTimeout(ctx, c.client.Options().ReadTimeout); err != nil {
			sub.Close()
			return nil, err
		}
		m.Subscribed()
	}
	background, cancel := context.WithCancel(context.Background())
	m.Publish = func(ctx context.Context, k string) error { return c.client.Publish(ctx, channel, sender+k).Err() }
	done := make(chan struct{})

	go func() {
		defer close(done)
		if !required {
			// 首次订阅放在后台，避免可选 Redis 离线拖慢启动。
			for sub.Subscribe(background, channel) != nil {
				select {
				case <-background.Done():
					return
				case <-time.After(time.Second):
				}
			}
		}
		messages := sub.ChannelWithSubscriptions()
		for {
			select {
			case <-background.Done():
				return
			case msg, ok := <-messages:
				if !ok {
					return
				}
				switch v := msg.(type) {
				case *redis.Subscription:
					if v.Kind == "subscribe" && v.Channel == channel {
						m.Subscribed()
					}
				case *redis.Message:
					if strings.HasPrefix(v.Payload, sender) {
						continue
					}
					if _, key, ok := strings.Cut(v.Payload, ":"); ok {
						m.Invalidate(context.Background(), key)
					}
				}
			}
		}
	}()
	return func(ctx context.Context) error {
		cancel()
		err := sub.Close()
		select {
		case <-done:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}, nil
}
