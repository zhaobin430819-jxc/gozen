package scaffold

import (
	"fmt"
	"io/fs"
	"net"
	"os"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
	"gozen.com/framework"
	"gozen.com/framework/internal/pkg/bffname"
	"gozen.com/framework/internal/pkg/codegen"
)

func BFF(dir, name, business string, port int) (string, int, error) {
	short := strings.TrimSuffix(name, "_bff")
	name = short + "_bff"
	if !bffname.Valid(name) {
		return "", 0, fmt.Errorf("无效的 BFF 名称，请使用 admin 或 admin_bff 形式")
	}
	root, closeProject, err := codegen.OpenProject(dir)
	if err != nil {
		return "", 0, err
	}
	defer closeProject()
	s, err := describe(root, business)
	if err != nil {
		return "", 0, err
	}
	s.BFF = name
	for _, file := range []string{"module.go", "service/" + business + ".go"} {
		info, err := root.Lstat("internal/module/" + business + "/" + file)
		if err != nil || !info.Mode().IsRegular() {
			return "", 0, fmt.Errorf("缺少模块 %s，请先运行 gozen module %s", business, business)
		}
	}
	port, err = choosePort(root, port)
	if err != nil {
		return "", 0, err
	}
	out := files{}
	cmd, app, bff := "cmd/"+name, "internal/app/"+name+".go", "internal/bff/"+name
	if err := out.middlewareDoc(root, sharedMiddleware); err != nil {
		return "", 0, err
	}
	// 与现有端共用进程管理入口。新端的路由和视图均写入自身目录。
	paths := []string{"cmd/web_bff/main.go", "cmd/web_bff/command/root.go", "internal/app/web_bff.go"}
	if business == "hello" {
		web, err := fs.Glob(gozen.Skeleton, "internal/bff/web_bff/*/*.go")
		if err != nil {
			return "", 0, err
		}
		paths = append(paths, web...)
	} else {
		if err := out.middlewareDoc(root, bff+"/middleware"); err != nil {
			return "", 0, err
		}
		for _, layer := range []string{"dto", "handler", "service", "router"} {
			file := business + ".go"
			if layer == "router" && business == "router" {
				file = "register.go"
			}
			if err := out.render(bff+"/"+layer+"/"+file, "bff/"+layer+".go.tmpl", s); err != nil {
				return "", 0, err
			}
		}
		if err := out.render(bff+"/router/router.go", "bff/routes.go.tmpl", s); err != nil {
			return "", 0, err
		}
	}
	replace := strings.NewReplacer("web_bff", name, "NewWebBFF", "New"+strings.ToUpper(short[:1])+short[1:]+"BFF", "网页端", "本端")
	for _, src := range paths {
		body, err := gozen.Skeleton.ReadFile(src)
		if err != nil {
			return "", 0, err
		}
		out[replace.Replace(src)] = rewriteImports([]byte(replace.Replace(string(body))), s.Path)
	}
	if err := out.render(bff+"/router/router_test.go", "bff/test.go.tmpl", s); err != nil {
		return "", 0, err
	}
	// 旧项目严格校验配置字段，增量生成时只为支持横幅的项目写入开关。
	_, bannerErr := root.Stat("internal/config/banner.go")
	if err := out.configs(name, port, bannerErr == nil); err != nil {
		return "", 0, err
	}
	return name, port, out.write(root, cmd, app, bff, "configs/"+name)
}

var environments = []struct {
	name   string
	offset int
}{
	{"local", -100}, {"dev", 0}, {"test", 100}, {"prod", 200},
}

func (f files) configs(name string, dev int, supportsBanner bool) error {
	for _, env := range environments {
		file := env.name
		if file == "local" {
			file = "local.example"
		}
		data := struct {
			Name, Short, Env string
			Port             int
			SupportsBanner   bool
		}{name, strings.TrimSuffix(name, "_bff"), env.name, dev + env.offset, supportsBanner}
		if err := f.render("configs/"+name+"/"+file+".yaml", "project/config.yaml.tmpl", data); err != nil {
			return err
		}
	}
	return nil
}

// 根据项目内已有的配置分配四个端口，忽略运行机器上的环境变量。
func choosePort(root *os.Root, requested int) (int, error) {
	used := map[int]string{}
	names, err := fs.Glob(root.FS(), "configs/*_bff/*.yaml")
	if err != nil {
		return 0, err
	}
	for _, name := range names {
		data, err := root.ReadFile(name)
		if err != nil {
			return 0, err
		}
		var cfg struct{ Server struct{ Addr string } }
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			return 0, fmt.Errorf("无法解析 %s 的监听地址", name)
		}
		if _, port, err := net.SplitHostPort(cfg.Server.Addr); err == nil {
			if n, err := strconv.Atoi(port); err == nil {
				used[n] = name
			}
		}
	}
	start := 8182
	if requested != 0 {
		start = requested
	}
	for dev := start; dev >= 101 && dev <= 65335; dev++ {
		free := true
		for _, env := range environments {
			port := dev + env.offset
			if file, ok := used[port]; ok {
				if requested != 0 {
					return 0, fmt.Errorf("%s 端口 %d 与 %s 冲突", env.name, port, file)
				}
				free = false
				break
			}
		}
		if free {
			return dev, nil
		}
	}
	return 0, fmt.Errorf("没有可用的四环境端口组合，开发端口须在 101 至 65335 之间")
}
