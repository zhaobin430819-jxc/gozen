package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

type Schedule struct {
	Name, Spec, Kind, Payload string
}

type plan struct {
	Schedule
	schedule cron.Schedule
	next     time.Time
}

// 固定间隔按同一个时间原点对齐，不依赖各个 Cron 进程的启动时间。
type interval int64

// 解析库会丢弃空列表项，并接受带多余范围的通配符。先检查结构，再交给它校验名称与取值。
var cronItem = regexp.MustCompile(`^(\*|[A-Za-z0-9]+(-[A-Za-z0-9]+)?)(/[0-9]+)?$`)

func parseCron(spec string) (cron.Schedule, error) {
	fields := strings.Fields(spec)
	if len(fields) != 5 {
		return nil, fmt.Errorf("需要五段 UTC Cron 表达式或 @every 间隔")
	}
	for i, field := range fields {
		if field == "?" && (i == 2 || i == 4) {
			continue
		}
		for item := range strings.SplitSeq(field, ",") {
			if !cronItem.MatchString(item) {
				return nil, fmt.Errorf("Cron 第 %d 段格式无效: %q", i+1, field)
			}
		}
	}
	return cron.ParseStandard(spec)
}

func (i interval) Next(t time.Time) time.Time {
	n := int64(i)
	return time.Unix((t.Unix()/n+1)*n, 0).UTC()
}

func plans(entries []Schedule) ([]plan, error) {
	seen := map[string]bool{}
	out := make([]plan, 0, len(entries))
	now := time.Now().UTC()
	for _, e := range entries {
		if !identifier.MatchString(e.Name) || len(e.Name) > 80 || seen[e.Name] {
			return nil, fmt.Errorf("定时任务名称无效或重复: %s", e.Name)
		}
		seen[e.Name] = true
		if e.Payload == "" {
			e.Payload = "{}"
		}
		if err := (Task{ID: e.Name, Kind: e.Kind, Payload: json.RawMessage(e.Payload)}).validate(); err != nil {
			return nil, fmt.Errorf("定时任务 %s: %w", e.Name, err)
		}
		spec := strings.TrimSpace(e.Spec)
		var schedule cron.Schedule
		if raw, ok := strings.CutPrefix(spec, "@every "); ok {
			delay, err := time.ParseDuration(raw)
			if err != nil || delay < time.Second || delay%time.Second != 0 {
				return nil, fmt.Errorf("%s 的间隔应为正整数秒", e.Name)
			}
			schedule = interval(delay / time.Second)
		} else {
			s, err := parseCron(spec)
			if err != nil {
				return nil, fmt.Errorf("定时任务 %s: %w", e.Name, err)
			}
			schedule = s
		}
		next := schedule.Next(now)
		if next.IsZero() {
			return nil, fmt.Errorf("定时任务 %s 没有可用的执行时间", e.Name)
		}
		out = append(out, plan{Schedule: e, schedule: schedule, next: next})
	}
	return out, nil
}

func (p plan) task() Task {
	return Task{ID: fmt.Sprintf("cron:%s:%d", p.Name, p.next.Unix()), Kind: p.Kind, Payload: json.RawMessage(p.Payload)}
}

// Cron 仅负责投递。多个调度进程在相同 UTC 时刻使用同一个任务 ID。
func (q *Queue) Cron(ctx context.Context, log *slog.Logger) error {
	entries, err := plans(q.cfg.Schedules)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return fmt.Errorf("未配置定时任务")
	}
	for ctx.Err() == nil {
		next := entries[0].next
		for _, p := range entries[1:] {
			if p.next.Before(next) {
				next = p.next
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Until(next)):
		}
		now := time.Now().UTC()
		for i := range entries {
			p := &entries[i]
			if p.next.After(now) {
				continue
			}
			task := p.task()
			created, err := q.Enqueue(ctx, task)
			if ctx.Err() != nil {
				return nil
			}
			if err != nil {
				log.Error("定时投递失败", "id", task.ID, "error", err)
			} else {
				log.Info("定时投递", "id", task.ID, "created", created)
			}
			p.next = p.schedule.Next(now)
			if p.next.IsZero() {
				return fmt.Errorf("定时任务 %s 无后续执行时间", p.Name)
			}
		}
	}
	return nil
}
