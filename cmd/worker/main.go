// worker 命令独立运行队列消费者或定时调度器，无需启动 HTTP 服务。
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"syscall"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"gozen.com/framework/internal/pkg/banner"
	"gozen.com/framework/internal/pkg/buildinfo"
	"gozen.com/framework/internal/worker"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	if err := command().ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func command() *cobra.Command {
	var env, file, id, payload string
	root := &cobra.Command{
		Use: "worker", Short: "消费、调度和管理后台任务",
		SilenceUsage: true, SilenceErrors: true,
		Version: fmt.Sprintf("%s commit=%s built=%s go=%s", buildinfo.Version, buildinfo.Commit, buildinfo.BuiltAt, runtime.Version()),
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().StringVar(&env, "env", "dev", "配置环境")
	root.PersistentFlags().StringVar(&file, "config", os.Getenv("WORKER_CONFIG"), "指定任务配置文件")
	root.AddCommand(&cobra.Command{Use: "version", Short: "显示版本", Args: cobra.NoArgs, Run: func(cmd *cobra.Command, args []string) {
		fmt.Fprintln(cmd.OutOrStdout(), "worker", root.Version)
	}})
	handlers := tasks()
	run := func(cmd *cobra.Command, args []string) error {
		if valid, _ := regexp.MatchString("^[a-zA-Z0-9_-]+$", env); !valid {
			return fmt.Errorf("无效环境名")
		}
		path := file
		if path == "" {
			path = filepath.Join("configs", "worker", env+".yaml")
		}
		cfg, err := worker.LoadConfig(path)
		if err != nil {
			return err
		}
		for _, schedule := range cfg.Schedules {
			if handlers[schedule.Kind] == nil {
				return fmt.Errorf("未注册定时任务类型 %q", schedule.Kind)
			}
		}
		if cmd.Name() == "validate" {
			fmt.Fprintln(cmd.OutOrStdout(), "valid", path)
			return nil
		}
		if cmd.Name() == "enqueue" && handlers[args[0]] == nil {
			return fmt.Errorf("未知任务类型 %q", args[0])
		}
		if cmd.Name() == "serve" || cmd.Name() == "cron" {
			// 后台任务的结构化日志使用标准错误，横幅单独写入标准输出。
			banner.Print(cmd.OutOrStdout(), cfg.Banner, "worker "+cmd.Name(), env)
		}
		ctx := cmd.Context()
		queue, err := worker.Open(ctx, cfg, os.Getenv("WORKER_REDIS_PASSWORD"))
		if err != nil {
			return err
		}
		defer queue.Close()
		log := slog.New(slog.NewJSONHandler(cmd.ErrOrStderr(), nil)).With("namespace", cfg.Namespace)
		out := json.NewEncoder(cmd.OutOrStdout())
		switch cmd.Name() {
		case "serve":
			log.Info("队列消费者启动", "concurrency", cfg.Concurrency)
			return queue.Serve(ctx, handlers, log)
		case "cron":
			log.Info("定时调度器启动", "schedules", len(cfg.Schedules))
			return queue.Cron(ctx, log)
		case "enqueue":
			return enqueueTask(ctx, queue.Enqueue, out, worker.Task{ID: id, Kind: args[0], Payload: json.RawMessage(payload)})
		case "cancel":
			state, err := queue.Cancel(ctx, args[0])
			if err != nil {
				return err
			}
			return out.Encode(map[string]string{"id": args[0], "state": state})
		default:
			status, err := queue.Status(ctx, args[0])
			if err != nil {
				return err
			}
			return out.Encode(status)
		}
	}
	config := &cobra.Command{Use: "config", Short: "管理任务配置"}
	config.AddCommand(&cobra.Command{Use: "validate", Args: cobra.NoArgs, Short: "离线校验配置", RunE: run})
	enqueue := &cobra.Command{Use: "enqueue <类型>", Args: cobra.ExactArgs(1), Short: "投递任务", RunE: run}
	enqueue.Flags().StringVar(&id, "id", "", "任务去重标识，默认生成 UUID")
	enqueue.Flags().StringVar(&payload, "payload", "{}", "JSON 任务参数")
	root.AddCommand(config, enqueue,
		&cobra.Command{Use: "serve", Args: cobra.NoArgs, Short: "前台消费队列", RunE: run},
		&cobra.Command{Use: "cron", Args: cobra.NoArgs, Short: "按 UTC 计划投递任务", RunE: run},
		&cobra.Command{Use: "status <任务ID>", Args: cobra.ExactArgs(1), Short: "查询任务状态", RunE: run},
		&cobra.Command{Use: "cancel <任务ID>", Args: cobra.ExactArgs(1), Short: "请求取消任务", RunE: run},
	)
	return root
}

// Redis 可能已接收任务但响应丢失。自动生成的 ID 必须在失败时也能找回。
func enqueueTask(ctx context.Context, send func(context.Context, worker.Task) (bool, error), out *json.Encoder, task worker.Task) error {
	generated := task.ID == ""
	if generated {
		task.ID = uuid.NewString()
	}
	created, err := send(ctx, task)
	if err == nil {
		err = out.Encode(map[string]any{"id": task.ID, "created": created})
	}
	if err != nil && generated {
		return fmt.Errorf("任务 %s 投递或输出失败，重试请保留原参数并指定 --id %s: %w", task.ID, task.ID, err)
	}
	return err
}
