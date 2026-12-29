package banner

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/pkg/buildinfo"
)

func TestPrint(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("BANNER_PRIVATE", "不应展开")
	print := func(enabled bool) string {
		var out bytes.Buffer
		Print(&out, config.Banner{Enabled: enabled}, "app_bff", "dev")
		return out.String()
	}
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile("banner.txt", []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	fallback := print(true)
	if !strings.Contains(fallback, "GoZen") || !strings.Contains(fallback, "app_bff") {
		t.Fatalf("内置横幅缺少框架或服务名：%q", fallback)
	}
	for _, body := range []string{" \t\n", strings.Repeat("x", 64<<10+1)} {
		write(body)
		if print(true) != fallback {
			t.Fatal("空白或超大文件应回退到内置横幅")
		}
	}
	write("  我的小店 100%\n{service} · {env} · {version}\n${BANNER_PRIVATE}\n")
	want := "  我的小店 100%\napp_bff · dev · " + buildinfo.Version + "\n${BANNER_PRIVATE}\n"
	if got := print(true); got != want {
		t.Fatalf("自定义横幅不匹配：%q", got)
	}
	if got := print(false); got != "" {
		t.Fatalf("关闭横幅后仍有输出：%q", got)
	}
	write("新横幅")
	if got := print(true); got != "新横幅\n" {
		t.Fatalf("未重新读取自定义内容：%q", got)
	}
}
