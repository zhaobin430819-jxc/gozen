package worker

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

//go:embed queue.lua
var scriptSource string
var script = redis.NewScript(scriptSource)

var (
	ErrConflict  = errors.New("任务 ID 已用于其他类型或内容")
	ErrNotFound  = errors.New("任务不存在或记录已过期")
	ErrLeaseLost = errors.New("任务租约已失效")
)

type Task struct {
	ID, Kind string
	Payload  json.RawMessage
	Attempt  int
}

func (t Task) validate() error {
	if !identifier.MatchString(t.ID) || !identifier.MatchString(t.Kind) {
		return fmt.Errorf("任务 ID 或类型无效")
	}
	if len(t.Payload) > 64<<10 || !json.Valid(t.Payload) {
		return fmt.Errorf("任务内容须为不超过 64 KiB 的 JSON")
	}
	return nil
}

type Status struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	State   string `json:"state"`
	Attempt int    `json:"attempt"`
	Reason  string `json:"reason,omitempty"`
}

type Queue struct {
	client *redis.Client
	cfg    Config
	index  string
}

// Open 使用独立连接池，不占用 BFF 资源。变更状态的命令不自动重放。
func Open(ctx context.Context, cfg Config, password string) (*Queue, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	c := redis.NewClient(&redis.Options{Addr: cfg.Redis.Addr, DB: cfg.Redis.DB, Username: cfg.Redis.Username, Password: password,
		DialTimeout: time.Second, ReadTimeout: time.Second, WriteTimeout: time.Second,
		ContextTimeoutEnabled: true, MaxRetries: -1, DialerRetries: 1,
	})
	if err := c.Ping(ctx).Err(); err != nil {
		c.Close()
		return nil, fmt.Errorf("连接任务 Redis 失败: %w", err)
	}
	return &Queue{client: c, cfg: cfg, index: "gozen:jobs:{" + cfg.Namespace + "}:due"}, nil
}

func (q *Queue) Close() error { return q.client.Close() }

func (q *Queue) run(ctx context.Context, op, id string, args ...any) *redis.Cmd {
	params := []any{op, id, q.cfg.Retention.Milliseconds()}
	return script.Run(ctx, q.client, []string{q.index}, append(params, args...)...)
}

// Enqueue 在同一命名空间按 ID 原子去重，重投相同内容时返回 false。
func (q *Queue) Enqueue(ctx context.Context, t Task) (bool, error) {
	if err := t.validate(); err != nil {
		return false, err
	}
	n, err := q.run(ctx, "enqueue", t.ID, t.Kind, []byte(t.Payload)).Int()
	if err != nil {
		return false, err
	}
	if n < 0 {
		return false, ErrConflict
	}
	return n == 1, nil
}

func (q *Queue) Status(ctx context.Context, id string) (Status, error) {
	if !identifier.MatchString(id) {
		return Status{}, fmt.Errorf("无效的任务 ID")
	}
	data, err := q.client.HGetAll(ctx, q.index+":"+id).Result()
	if err != nil {
		return Status{}, err
	}
	if len(data) == 0 {
		return Status{}, ErrNotFound
	}
	n, err := strconv.Atoi(data["attempt"])
	if err != nil {
		return Status{}, err
	}
	return Status{ID: id, Kind: data["kind"], State: data["state"], Attempt: n, Reason: data["reason"]}, nil
}

func (q *Queue) Cancel(ctx context.Context, id string) (string, error) {
	if !identifier.MatchString(id) {
		return "", fmt.Errorf("无效的任务 ID")
	}
	state, err := q.run(ctx, "cancel", id).Text()
	if state == "missing" {
		return "", ErrNotFound
	}
	return state, err
}

type delivery struct {
	Task
	owner string
}

func (q *Queue) claim(ctx context.Context) (*delivery, error) {
	token := uuid.NewString()
	fields, err := q.run(ctx, "claim", "", token, q.cfg.Lease.Milliseconds(), q.cfg.MaxAttempts).StringSlice()
	if err != nil || len(fields) == 0 {
		return nil, err
	}
	if len(fields) != 3 {
		return nil, fmt.Errorf("任务记录损坏")
	}
	return &delivery{Task: Task{ID: fields[0], Kind: fields[1], Payload: json.RawMessage(fields[2])}, owner: token}, nil
}

// 领取只预留任务。进入处理器前确认持有者并续租，确认响应丢失时可用同一凭据再确认一次。
func (q *Queue) start(ctx context.Context, d *delivery) error {
	for i := 0; ; i++ {
		sent := time.Now()
		result, err := q.run(ctx, "start", d.ID, d.owner, q.cfg.Lease.Milliseconds()).Text()
		if err != nil {
			var serverError redis.Error
			if i == 0 && ctx.Err() == nil && !errors.As(err, &serverError) {
				continue
			}
			return err
		}
		// 进程可能在 Redis 已确认、响应交给调用方之前被挂起。
		if result == "lost" || time.Since(sent) >= q.cfg.Lease-time.Millisecond {
			return ErrLeaseLost
		}
		d.Attempt, err = strconv.Atoi(result)
		return err
	}
}

func (q *Queue) renew(ctx context.Context, d *delivery) (string, error) {
	return q.run(ctx, "renew", d.ID, d.owner, q.cfg.Lease.Milliseconds()).Text()
}

func (q *Queue) finish(ctx context.Context, d *delivery, reason string) (string, error) {
	state, err := q.run(ctx, "finish", d.ID, d.owner, reason, q.cfg.MaxAttempts, q.cfg.RetryDelay.Milliseconds()).Text()
	if state == "lost" || state == "missing" {
		return "", ErrLeaseLost
	}
	return state, err
}
