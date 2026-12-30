package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"gozen.com/framework/internal/pkg/buildinfo"
	"gozen.com/framework/internal/scaffold"
)

func main() {
	if err := command().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func command() *cobra.Command {
	var dir, module string
	var port int
	root := &cobra.Command{
		Use: "gozen", Short: "生成、开发和构建 GoZen 项目",
		SilenceErrors: true, SilenceUsage: true,
		Version: fmt.Sprintf("%s commit=%s built=%s", buildinfo.Version, buildinfo.Commit, buildinfo.BuiltAt),
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().StringVarP(&dir, "dir", "d", ".", "项目根目录")
	version := &cobra.Command{
		Use: "version", Short: "显示版本及构建信息", Args: cobra.NoArgs,
		Run: func(cmd *cobra.Command, _ []string) {
			fmt.Fprintln(cmd.OutOrStdout(), "gozen version", root.Version)
		},
	}
	create := &cobra.Command{
		Use: "init <Go模块路径>", Short: "在空目录创建独立项目",
		Example: "  gozen init example.com/shop --dir shop", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := scaffold.Init(dir, args[0]); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "已在 %s 创建项目 %s。进入项目后运行 make build test。\n", dir, args[0])
			return nil
		},
	}
	business := &cobra.Command{
		Use: "module <名称>", Short: "生成共享业务模块、内存仓储和测试",
		Example: "  gozen module order", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := scaffold.Module(dir, args[0]); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "已创建 internal/module/%s。可用 gozen bff admin --module %s 接入新端。\n", args[0], args[0])
			return nil
		},
	}
	bff := &cobra.Command{
		Use: "bff <名称>", Short: "生成独立 BFF、接口和各环境配置",
		Example: "  gozen bff admin --module order", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if port == 0 && cmd.Flags().Changed("port") {
				return fmt.Errorf("请指定有效的开发端口")
			}
			name, dev, err := scaffold.BFF(dir, args[0], module, port)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "已创建 %s。运行 go run ./cmd/%s serve --env dev 后访问 http://127.0.0.1:%d/docs\n", name, name, dev)
			return nil
		},
	}
	bff.Flags().StringVar(&module, "module", "hello", "接入由 gozen module 生成的模块，默认使用 hello")
	bff.Flags().IntVar(&port, "port", 0, "开发端口，默认从 8182 开始选择不冲突的端口")
	var shared bool
	var target string
	middleware := &cobra.Command{
		Use: "middleware <名称>", Short: "生成公用或端内 Gin 业务中间件",
		Example: "  gozen middleware audit --shared\n  gozen middleware audit --bff admin", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			file, err := scaffold.Middleware(dir, args[0], shared, target)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "已创建 %s。请在需要的业务路由组中显式注册。\n", file)
			return nil
		},
	}
	middleware.Flags().BoolVar(&shared, "shared", false, "供多个 BFF 复用")
	middleware.Flags().StringVar(&target, "bff", "", "指定已有端，例如 admin 或 admin_bff")
	middleware.MarkFlagsMutuallyExclusive("shared", "bff")
	root.AddCommand(create, business, bff, middleware, version, devCommand(&dir), buildCommand(&dir), verifyCommand(&dir))
	return root
}
