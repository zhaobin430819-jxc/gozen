//go:build integration

package hellomysql

import (
	"log/slog"
	"os"
	"testing"
	"time"

	"gozen.com/framework/internal/bootstrap"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/module/hello/dto"
	"gozen.com/framework/internal/module/hello/service"
)

// TestAdapter 仅针对完成示例迁移的独立数据库运行。
func TestAdapter(t *testing.T) {
	c := config.Config{MySQL: config.MySQL{Enabled: true, DSN: os.Getenv("INTEGRATION_MYSQL_DSN"), MaxOpen: 1, QueryTimeout: 3 * time.Second, SlowThreshold: time.Second}}
	if c.MySQL.DSN == "" {
		t.Fatal("请设置独立测试库 INTEGRATION_MYSQL_DSN")
	}
	resources, err := bootstrap.Open(t.Context(), "example", c, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer resources.Close()
	db, ok := resources.MySQL()
	if !ok {
		t.Fatal("数据库未启用")
	}
	greetings := service.NewHello(NewMySQL(db))
	got, err := greetings.Greet(t.Context(), dto.GreetInput{Name: "Ada", Lang: "en"})
	if err != nil || got.Message != "Hello, Ada!" {
		t.Fatal(got, err)
	}
}
