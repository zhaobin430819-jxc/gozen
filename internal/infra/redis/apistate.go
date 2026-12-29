package redis

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

// 校验持有者后才释放，防止慢请求误删过期后被其他请求占用的键。
var deleteIfEqual = redis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
    return redis.call("DEL", KEYS[1])
end
return 0
`)

func (c *Client) DeleteIfEqual(ctx context.Context, key string, value []byte) error {
	return deleteIfEqual.Run(ctx, c.client, []string{key}, value).Err()
}

// 首次计数与设置有效期由同一条 SET 完成，达到上限后只读取剩余时间。
var take = redis.NewScript(`
local count = redis.call("GET", KEYS[1])
if not count then
    redis.call("SET", KEYS[1], 1, "PX", ARGV[2])
    return 0
end
local ttl = redis.call("PTTL", KEYS[1])
if ttl < 0 then return -1 end
if tonumber(count) >= tonumber(ARGV[1]) then return math.max(1, ttl) end
redis.call("INCR", KEYS[1])
return 0
`)

func (c *Client) Take(ctx context.Context, key string, limit int, window time.Duration) (time.Duration, error) {
	ms, err := take.Run(ctx, c.client, []string{key}, limit, window.Milliseconds()).Int64()
	if err != nil {
		return 0, err
	}
	if ms < 0 || ms > (1<<63-1)/int64(time.Millisecond) {
		return 0, errors.New("invalid rate limit window")
	}
	return time.Duration(ms) * time.Millisecond, nil
}
