package redis

import (
	"context"
	"errors"
	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel/attribute"
	"gozen.com/framework/internal/infra/tracing"
	"time"
)

type hook struct{}

func (hook) DialHook(next redis.DialHook) redis.DialHook { return next }
func (hook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		return observe(ctx, cmd.Name(), func(ctx context.Context) error { return next(ctx, cmd) })
	}
}
func (hook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		return observe(ctx, "pipeline", func(ctx context.Context) error { return next(ctx, cmds) })
	}
}
func observe(ctx context.Context, op string, fn func(context.Context) error) error {
	ctx, end := tracing.Client(ctx, "redis "+op, time.Now(), attribute.String("db.system.name", "redis"))
	err := fn(ctx)
	if errors.Is(err, redis.Nil) {
		end(nil)
	} else {
		end(err)
	}
	return err
}
