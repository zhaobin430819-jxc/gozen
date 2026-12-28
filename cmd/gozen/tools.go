package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"gozen.com/framework/internal/tooling"
)

func devCommand(dir *string) *cobra.Command {
	var opts tooling.DevOptions
	cmd := &cobra.Command{
		Use: "dev [端名]", Short: "监听源码变化，自动编译并重启指定 BFF",
		Example: "  gozen dev admin --env dev", Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := "web_bff"
			if len(args) != 0 {
				name = args[0]
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
			defer stop()
			return tooling.Dev(ctx, *dir, name, opts, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
	cmd.Flags().StringVar(&opts.Env, "env", "dev", "运行环境")
	cmd.Flags().StringVar(&opts.Config, "config", "", "配置文件，默认使用对应端的环境配置")
	cmd.Flags().DurationVar(&opts.Debounce, "debounce", 350*time.Millisecond, "合并连续保存的静默时间")
	cmd.Flags().DurationVar(&opts.StopTimeout, "stop-timeout", 30*time.Second, "等待当前服务进程组优雅退出的上限")
	return cmd
}

func buildCommand(dir *string) *cobra.Command {
	var opts tooling.BuildOptions
	cmd := &cobra.Command{
		Use: "build [命令...]", Short: "跨平台构建 BFF、Worker 和 CLI，生成 SHA256SUMS",
		Example: "  gozen build web app --targets linux/amd64,linux/arm64 --out bin/release", Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
			defer stop()
			return tooling.Build(ctx, *dir, args, opts, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
	cmd.Flags().StringSliceVar(&opts.Targets, "targets", tooling.Targets(), "目标平台，以逗号分隔")
	cmd.Flags().StringVar(&opts.Out, "out", "", "新的输出目录，默认为 bin/dist/<版本>")
	cmd.Flags().StringVar(&opts.Version, "version", "dev", "写入产物的版本号")
	cmd.Flags().StringVar(&opts.Commit, "commit", "unknown", "提交标识")
	cmd.Flags().StringVar(&opts.BuiltAt, "built-at", "", "构建时间，使用 RFC3339 格式，默认取当前时间")
	return cmd
}

func verifyCommand(dir *string) *cobra.Command {
	return &cobra.Command{
		Use: "verify <产物目录>", Short: "核对产物平台、命令、执行权限和 SHA256SUMS",
		Example: "  gozen verify bin/release", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			count, err := tooling.Verify(*dir, args[0])
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "校验通过，共 %d 个产物\n", count)
			return nil
		},
	}
}
