package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	driver "github.com/go-sql-driver/mysql"
	"go.opentelemetry.io/otel/attribute"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/tracing"
	"gozen.com/framework/internal/pkg/requestid"
)

type Database struct {
	healthy      atomic.Bool
	ORM          *gorm.DB
	pool         *sql.DB
	QueryTimeout time.Duration
}

func New(ctx context.Context, c config.MySQL, log *slog.Logger) (*Database, error) {
	client, err := NewPool(c, log)
	if err != nil {
		return nil, err
	}
	if err = client.Ping(ctx); err != nil {
		client.Close()
		return nil, fmt.Errorf("MySQL ping failed (%T)", err)
	}
	return client, nil
}

// NewPool 创建连接池，首次连接由调用方触发。
func NewPool(c config.MySQL, log *slog.Logger) (*Database, error) {
	dsn, err := driver.ParseDSN(c.DSN)
	if err != nil {
		return nil, errors.New("invalid MYSQL_DSN")
	}
	if dsn.Timeout == 0 {
		dsn.Timeout = c.DialTimeout
	}
	if dsn.ReadTimeout == 0 {
		dsn.ReadTimeout = c.ReadTimeout
	}
	if dsn.WriteTimeout == 0 {
		dsn.WriteTimeout = c.WriteTimeout
	}
	dsn.Logger = driverLog{log}
	connector, err := driver.NewConnector(dsn)
	if err != nil {
		return nil, errors.New("cannot configure MySQL connector")
	}
	pool := sql.OpenDB(connector)
	pool.SetMaxOpenConns(c.MaxOpen)
	pool.SetMaxIdleConns(c.MaxIdle)
	pool.SetConnMaxLifetime(c.ConnMaxLifetime)
	pool.SetConnMaxIdleTime(c.ConnMaxIdleTime)

	orm, err := gorm.Open(mysql.New(mysql.Config{Conn: pool, SkipInitializeWithVersion: true}), &gorm.Config{
		DisableAutomaticPing: true,
		Logger:               ormLog{log: log, slow: c.SlowThreshold, level: logger.Warn},
	})
	if err != nil {
		pool.Close()
		return nil, errors.New("GORM initialization failed")
	}
	return &Database{ORM: orm, pool: pool, QueryTimeout: c.QueryTimeout}, nil
}

func (d *Database) Ping(ctx context.Context) error {
	err := d.pool.PingContext(ctx)
	d.healthy.Store(err == nil)
	return err
}

func (d *Database) Close() error { return d.pool.Close() }

type driverLog struct{ log *slog.Logger }

func (l driverLog) Print(...any) { l.log.Error("MySQL driver error") }

type ormLog struct {
	log   *slog.Logger
	slow  time.Duration
	level logger.LogLevel
}

func (l ormLog) LogMode(level logger.LogLevel) logger.Interface { l.level = level; return l }

func (l ormLog) Info(ctx context.Context, msg string, args ...any) {
	if l.level >= logger.Info {
		l.log.InfoContext(ctx, fmt.Sprintf(msg, args...), "request_id", requestid.From(ctx))
	}
}

func (l ormLog) Warn(ctx context.Context, msg string, args ...any) {
	if l.level >= logger.Warn {
		l.log.WarnContext(ctx, fmt.Sprintf(msg, args...), "request_id", requestid.From(ctx))
	}
}

func (l ormLog) Error(ctx context.Context, msg string, args ...any) {
	if l.level >= logger.Error {
		l.log.ErrorContext(ctx, fmt.Sprintf(msg, args...), "request_id", requestid.From(ctx))
	}
}

func (l ormLog) Trace(ctx context.Context, begin time.Time, _ func() (string, int64), err error) {
	ctx, end := tracing.Client(ctx, "mysql query", begin, attribute.String("db.system.name", "mysql"))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		end(nil)
	} else {
		end(err)
	}
	elapsed := time.Since(begin)
	attrs := []any{"request_id", requestid.From(ctx), "latency", elapsed}
	// 禁止在日志中输出查询参数或代入参数后的 SQL。
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) && l.level >= logger.Error {
		l.log.ErrorContext(ctx, "database query failed", append(attrs, "error_type", fmt.Sprintf("%T", err))...)
	} else if elapsed >= l.slow && l.level >= logger.Warn {
		l.log.WarnContext(ctx, "slow query", attrs...)
	}
}

func (d *Database) Pool() *sql.DB { return d.pool }
