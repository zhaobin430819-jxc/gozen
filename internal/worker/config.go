// worker 包提供独立的 Redis 任务队列、并发消费和定时投递。
package worker

import (
	"fmt"
	"maps"
	"net"
	"regexp"
	"strconv"
	"time"

	"gozen.com/framework/internal/config"
)

type Config struct {
	Banner config.Banner
	Redis  struct {
		Addr, Username string
		DB             int
	}
	Namespace    string
	Concurrency  int
	MaxAttempts  int
	PollInterval time.Duration
	TaskTimeout  time.Duration
	Lease        time.Duration
	RetryDelay   time.Duration
	Retention    time.Duration
	DrainTimeout time.Duration
	Schedules    []Schedule
}

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

// LoadConfig 只读取任务相关配置。Redis 密码由命令入口单独从环境变量注入。
func LoadConfig(file string) (Config, error) {
	var c Config
	defaults := map[string]any{
		"redis.addr": "127.0.0.1:6379", "redis.username": "", "redis.db": 0,
		"namespace": "", "concurrency": 4, "maxAttempts": 3,
		"pollInterval": "200ms", "taskTimeout": "30s", "lease": "15s",
		"retryDelay": "1s", "retention": "24h", "drainTimeout": "30s",
	}
	maps.Copy(defaults, config.BannerDefaults())
	err := config.LoadFile(file, &c, config.FileOptions{EnvPrefix: "WORKER", Defaults: defaults})
	return c, err
}

func (c Config) Validate() error {
	host, port, err := net.SplitHostPort(c.Redis.Addr)
	n, e := strconv.Atoi(port)
	if err != nil || host == "" || e != nil || n < 1 || n > 65535 || c.Redis.DB < 0 {
		return fmt.Errorf("Redis 地址或数据库编号无效")
	}
	if !identifier.MatchString(c.Namespace) {
		return fmt.Errorf("任务命名空间无效")
	}
	if c.Concurrency < 1 || c.Concurrency > 256 || c.MaxAttempts < 1 || c.MaxAttempts > 100 {
		return fmt.Errorf("concurrency 应为 1 到 256，maxAttempts 应为 1 到 100")
	}
	for name, d := range map[string]time.Duration{
		"pollInterval": c.PollInterval, "taskTimeout": c.TaskTimeout, "retryDelay": c.RetryDelay,
		"drainTimeout": c.DrainTimeout, "lease": c.Lease, "retention": c.Retention,
	} {
		if d < time.Millisecond || d > 365*24*time.Hour {
			return fmt.Errorf("%s 应在 1 毫秒到 365 天之间", name)
		}
	}
	if c.Lease < 3*time.Second || c.PollInterval < 10*time.Millisecond {
		return fmt.Errorf("lease 至少为 3 秒，pollInterval 至少为 10 毫秒")
	}
	_, err = plans(c.Schedules)
	return err
}
