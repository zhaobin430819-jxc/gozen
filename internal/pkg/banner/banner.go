// banner 包负责在服务启动时向控制台输出项目横幅。
package banner

import (
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"

	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/pkg/buildinfo"
)

const Default = "GoZen {version}  ·  {service}  ·  {env}\n"

// Print 只替换公开的启动信息，保留自定义图案的缩进和换行。
func Print(out io.Writer, cfg config.Banner, service, env string) {
	if !cfg.Enabled {
		return
	}
	text := strings.NewReplacer(
		"{service}", service,
		"{env}", env,
		"{version}", buildinfo.Version,
	).Replace(readText())
	fmt.Fprintln(out, strings.TrimRight(text, "\r\n"))
}

func readText() string {
	// 横幅是可选文件，不能让管道或超大文件阻塞服务启动。
	const limit = 64 << 10
	f, err := os.OpenFile("banner.txt", os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return Default
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return Default
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit || strings.TrimSpace(string(data)) == "" {
		return Default
	}
	return string(data)
}
