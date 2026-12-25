//go:build integration

package integration

import (
	"context"
	"errors"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/database"
	"log/slog"
	"os"
	"testing"
	"time"
)

// 使用连接内临时表验证提交和回滚，连接关闭后由 MySQL 清理表。
func TestTransaction(t *testing.T) {
	dsn := os.Getenv("INTEGRATION_MYSQL_DSN")
	if dsn == "" {
		t.Fatal("请设置独立测试库 INTEGRATION_MYSQL_DSN")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	db, err := database.New(ctx, config.MySQL{DSN: dsn, MaxOpen: 1, MaxIdle: 1, SlowThreshold: time.Second}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Session(ctx).Exec("CREATE TEMPORARY TABLE tx_test (id INT PRIMARY KEY) ENGINE=InnoDB").Error; err != nil {
		t.Fatal(err)
	}
	rollback := errors.New("回滚")
	for i := 1; i <= 2; i++ {
		err := db.WithinTransaction(ctx, func(tx context.Context) error {
			if err := db.Session(tx).Exec("INSERT INTO tx_test VALUES (?)", i).Error; err != nil {
				return err
			}
			if i == 2 {
				return rollback
			}
			return nil
		})
		if i == 1 && err != nil || i == 2 && !errors.Is(err, rollback) {
			t.Fatal(err)
		}
	}
	var ids []int
	if err := db.Session(ctx).Table("tx_test").Pluck("id", &ids).Error; err != nil || len(ids) != 1 || ids[0] != 1 {
		t.Fatal(ids, err)
	}
}
