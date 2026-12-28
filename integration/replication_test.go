//go:build integration

package integration

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"gozen.com/framework/internal/bootstrap"
	"gozen.com/framework/internal/config"
)

// 只读取容器标识、项目、服务名及端口，不输出容器中的凭据。
const mysqlIdentity = `{{.Id}} {{index .Config.Labels "com.docker.compose.project"}} {{index .Config.Labels "com.docker.compose.service"}} {{range (index .NetworkSettings.Ports "3306/tcp")}}{{.HostIp}}:{{.HostPort}}{{end}}`

func matchesMySQL(project, container, service, dsn, identity string) bool {
	if !regexp.MustCompile("^gozen-check-[a-f0-9]{12}$").MatchString(project) || !regexp.MustCompile("^[a-f0-9]{64}$").MatchString(container) {
		return false
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || cfg.Net != "tcp" || cfg.DBName != "gozen_test" || cfg.User != "gozen_test" || !strings.HasPrefix(cfg.Addr, "127.0.0.1:") {
		return false
	}
	return strings.TrimSpace(identity) == strings.Join([]string{container, project, service, cfg.Addr}, " ")
}

func checkMySQLTarget(t *testing.T, ctx context.Context, container, service, dsn string) {
	t.Helper()
	out, err := exec.CommandContext(ctx, "docker", "container", "inspect", "--format", mysqlIdentity, "--", container).Output()
	if err != nil || !matchesMySQL(os.Getenv("GOZEN_TEST_PROJECT"), container, service, dsn, string(out)) {
		t.Fatalf("无法确认 %s 属于本次隔离联调，拒绝注入故障，检查结果 %v", service, err)
	}
}

func TestMySQLTargetGuard(t *testing.T) {
	id := strings.Repeat("a", 64)
	project := "gozen-check-123456abcdef"
	dsn := "gozen_test@tcp(127.0.0.1:3310)/gozen_test"
	identity := id + " " + project + " replica 127.0.0.1:3310"
	if !matchesMySQL(project, id, "replica", dsn, identity) {
		t.Fatal("应接受本次项目的从库")
	}
	for _, bad := range []string{
		strings.Replace(identity, id, strings.Repeat("b", 64), 1),
		strings.Replace(identity, project, "gozen-check-123456abcdee", 1),
		strings.Replace(identity, "replica", "mysql", 1),
		strings.Replace(identity, "3310", "3311", 1),
	} {
		if matchesMySQL(project, id, "replica", dsn, bad) {
			t.Fatal("未拒绝错误目标", bad)
		}
	}
	if matchesMySQL("other", id, "replica", dsn, strings.Replace(identity, project, "other", 1)) {
		t.Fatal("不应接受其他项目")
	}
}

type replicaControl func(context.Context, string) error

// 在注入前登记恢复操作。即使控制命令超时，服务端也可能已经完成变更。
func injectFault(t *testing.T, ctx context.Context, run replicaControl, apply, undo string) func() {
	t.Helper()
	active := true
	restore := func() error {
		if !active {
			return nil
		}
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := run(cleanup, undo); err != nil {
			return err
		}
		active = false
		return nil
	}
	t.Cleanup(func() {
		if err := restore(); err != nil {
			t.Errorf("从库清理失败 %s: %v", undo, err)
		}
	})
	if err := run(ctx, apply); err != nil {
		t.Fatalf("从库故障注入失败 %s: %v", apply, err)
	}
	return func() {
		t.Helper()
		if err := restore(); err != nil {
			t.Fatalf("从库恢复失败 %s: %v", undo, err)
		}
	}
}

// 只有验证脚本创建的临时从库才接受故障注入。管理连接使用容器内的本地套接字。
func TestReplicaFailover(t *testing.T) {
	container := os.Getenv("GOZEN_REPLICA_CONTAINER")
	if container == "" {
		t.Skip("仅在隔离联调中控制从库")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	checkMySQLTarget(t, ctx, os.Getenv("GOZEN_PRIMARY_CONTAINER"), "mysql", os.Getenv("INTEGRATION_MYSQL_DSN"))
	checkMySQLTarget(t, ctx, container, "replica", os.Getenv("INTEGRATION_REPLICA_DSN"))
	control := func(ctx context.Context, sql string) error {
		cmd := exec.CommandContext(ctx, "docker", "exec", "-i", container, "sh", "-c",
			`MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot`)
		cmd.Stdin = strings.NewReader(sql + ";\n")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("从库控制失败 %w %s", err, out)
		}
		return nil
	}
	primary := config.MySQL{Enabled: true, DSN: os.Getenv("INTEGRATION_MYSQL_DSN"), MaxOpen: 3, MaxIdle: 2,
		DialTimeout: time.Second, ReadTimeout: time.Second, WriteTimeout: time.Second, SlowThreshold: time.Second}
	reader := primary
	reader.DSN, reader.Required = os.Getenv("INTEGRATION_REPLICA_DSN"), new(false)
	primary.Replicas = []string{"reader"}
	cfg := config.Config{MySQL: primary, MySQLInstances: map[string]config.MySQL{"reader": reader},
		Health: config.Health{Timeout: time.Second, Interval: 200 * time.Millisecond}}
	r, err := bootstrap.Open(ctx, "replication", cfg, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	})
	db, _ := r.MySQL()
	// 使用同一条查询同时确认物理节点与数据版本，避免把回主读误判为复制追平。
	check := func(session *gorm.DB, id, revision int) error {
		var node, value int
		if err := session.Raw("SELECT @@server_id, revision FROM routing_probe WHERE id=1").Row().Scan(&node, &value); err != nil {
			return err
		}
		if node != id || value != revision {
			return fmt.Errorf("节点/版本为 %d/%d，期望 %d/%d", node, value, id, revision)
		}
		return nil
	}
	wait := func(phase, state string, node, revision int, start time.Time) {
		t.Helper()
		for {
			status, _ := r.Status("mysql.reader")
			var err error
			if status == state {
				err = check(db.Session(ctx), node, revision)
				if err == nil {
					t.Logf("%s耗时 %s，节点 %d，版本 %d", phase, time.Since(start), node, revision)
					return
				}
			}
			if time.Since(start) > 10*time.Second || ctx.Err() != nil {
				t.Fatalf("%s超时，从库状态 %s，查询结果 %v", phase, status, err)
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
	write := func(sql string) {
		t.Helper()
		if err := db.Session(ctx).Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	write("CREATE TABLE routing_probe (id INT PRIMARY KEY, revision INT NOT NULL)")
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := db.Session(cleanup).Exec("DROP TABLE routing_probe").Error; err != nil {
			t.Error(err)
		}
	})
	write("INSERT INTO routing_probe VALUES (1,1)")
	wait("首次复制", "healthy", 2, 1, time.Now())
	resume := injectFault(t, ctx, control, "STOP REPLICA SQL_THREAD", "START REPLICA SQL_THREAD")
	write("UPDATE routing_probe SET revision=2 WHERE id=1")
	if err := check(db.Session(ctx), 2, 1); err != nil {
		t.Fatal(err)
	}
	if err := check(db.Primary(ctx), 1, 2); err != nil {
		t.Fatal(err)
	}
	if err := db.WithinTransaction(ctx, func(tx context.Context) error {
		if err := db.Session(tx).Exec("UPDATE routing_probe SET revision=3 WHERE id=1").Error; err != nil {
			return err
		}
		return check(db.Session(tx), 1, 3)
	}); err != nil {
		t.Fatal(err)
	}
	resume()
	wait("复制追平", "healthy", 2, 3, time.Now())

	// 离线模式断开普通业务连接，保留管理连接和复制线程。
	start := time.Now()
	online := injectFault(t, ctx, control, "SET GLOBAL offline_mode=ON", "SET GLOBAL offline_mode=OFF")
	wait("摘除并回主", "unavailable", 1, 3, start)
	if err := r.Check(ctx); err != nil {
		t.Fatal("可选从库离线影响就绪", err)
	}
	write("UPDATE routing_probe SET revision=4 WHERE id=1")
	if err := check(db.Session(ctx), 1, 4); err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	online()
	wait("恢复从库读", "healthy", 2, 4, start)

	// 取消原上下文并提前退出，刻意不调用手动恢复，验证两项清理均生效。
	t.Run("提前退出", func(t *testing.T) {
		faultCtx, stop := context.WithCancel(ctx)
		defer stop()
		injectFault(t, faultCtx, control, "STOP REPLICA SQL_THREAD", "START REPLICA SQL_THREAD")
		injectFault(t, faultCtx, control, "SET GLOBAL offline_mode=ON", "SET GLOBAL offline_mode=OFF")
	})
	write("UPDATE routing_probe SET revision=5 WHERE id=1")
	wait("提前退出后恢复连接与复制", "healthy", 2, 5, time.Now())
}
