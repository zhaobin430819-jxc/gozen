package appcli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"github.com/spf13/cobra"
	"gozen.com/framework/internal/app"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/pkg/banner"
	"gozen.com/framework/internal/pkg/buildinfo"
	"gozen.com/framework/internal/pkg/process"
)

type Factory func(config.Options) (*app.Application, error)

func New(name string, factory Factory) *cobra.Command {
	var opts config.Options
	root := &cobra.Command{Use: name, SilenceErrors: true, SilenceUsage: true, Args: cobra.NoArgs}
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().StringVar(&opts.File, "config", "", "path to YAML configuration")
	root.PersistentFlags().StringVar(&opts.Env, "env", "", "选择配置环境，例如 local（默认）、dev、test、prod")
	root.AddCommand(&cobra.Command{Use: "version", Short: "Print version", Args: cobra.NoArgs, Run: func(cmd *cobra.Command, _ []string) {
		fmt.Fprintf(cmd.OutOrStdout(), "%s %s commit=%s built=%s go=%s\n", name, buildinfo.Version, buildinfo.Commit, buildinfo.BuiltAt, runtime.Version())
	}})
	cfg := &cobra.Command{Use: "config", Short: "Manage configuration"}
	cfg.AddCommand(&cobra.Command{Use: "validate", Short: "Validate without connecting to dependencies", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := factory(opts)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "valid %s\n", a.Config.File)
			return nil
		}})
	root.AddCommand(cfg)
	for _, action := range []string{"serve", "start", "stop", "restart", "status"} {
		sub := &cobra.Command{Use: action, Args: cobra.NoArgs, Short: action + " " + name}
		var force bool
		if action == "stop" || action == "restart" {
			sub.Flags().BoolVar(&force, "force", false, "send SIGKILL after shutdown timeout")
		}
		sub.RunE = func(cmd *cobra.Command, _ []string) error {
			var a *app.Application
			var c config.Config
			var err error
			if action == "status" || action == "stop" {
				c, err = config.LoadRuntime(name, opts)
			} else {
				a, err = factory(opts)
				if err == nil {
					c = a.Config
				}
			}
			if err != nil {
				return err
			}
			m := process.New(name, c.Runtime, c.Server)
			ctx := cmd.Context()
			switch action {
			case "serve":
				return serve(cmd, a, m)
			case "status":
				pid, err := m.PID()
				if err != nil {
					return err
				}
				if pid == 0 {
					return fmt.Errorf("%s stopped pid=0", name)
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s running pid=%d\n", name, pid)
				return nil
			case "stop", "restart":
				pid, err := m.Stop(ctx, force)
				if err != nil {
					return fmt.Errorf("stop pid=%d: %w", pid, err)
				}
				if pid == 0 {
					fmt.Fprintf(cmd.OutOrStdout(), "%s not running\n", name)
				} else {
					fmt.Fprintf(cmd.OutOrStdout(), "%s stopped pid=%d\n", name, pid)
				}
				if action == "stop" {
					return nil
				}
			}
			pid, err := m.Start(ctx, c.File, c.Env)
			if err != nil {
				return err
			}
			// 后台启动只在交互终端显示横幅，保留脚本读取的 PID 输出。
			if out, ok := cmd.ErrOrStderr().(*os.File); ok {
				if info, err := out.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
					banner.Print(out, c.Banner, name, c.Env)
				}
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s running pid=%d\n", name, pid)
			return nil
		}
		root.AddCommand(sub)
	}
	return root
}

func serve(cmd *cobra.Command, a *app.Application, m *process.Manager) (err error) {
	release, err := m.Acquire()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	if !process.IsBackgroundChild() {
		banner.Print(cmd.ErrOrStderr(), a.Config.Banner, cmd.Parent().Name(), a.Config.Env)
	}
	return a.Serve(cmd.Context(), process.NotifyListening)
}

func Execute(root *cobra.Command) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() { <-ctx.Done(); stop() }()
	if err := root.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
