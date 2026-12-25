package database

import (
	"context"
	"database/sql"
	"sync/atomic"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/plugin/dbresolver"
)

// UseReplicas 在组装阶段绑定已注册的连接池，连接的关闭仍由各实例负责。
func (d *Database) UseReplicas(readers ...*Database) error {
	if len(readers) == 0 {
		return nil
	}
	pool := &readPool{DB: d.pool, readers: readers}
	dialect := mysql.New(mysql.Config{Conn: pool, SkipInitializeWithVersion: true})
	return d.ORM.Use(dbresolver.Register(dbresolver.Config{Replicas: []gorm.Dialector{dialect}}))
}

// Primary 强制读取主库，保留当前事务。
func (d *Database) Primary(ctx context.Context) *gorm.DB {
	return d.Session(ctx).Clauses(dbresolver.Write)
}

type readPool struct {
	*sql.DB
	readers []*Database
	next    atomic.Uint64
}

// 仅在路由时回退主库，执行失败的语句不重放。
func (p *readPool) pick() *Database {
	n := uint64(len(p.readers))
	start := p.next.Add(1) - 1
	for i := uint64(0); i < n; i++ {
		db := p.readers[(start+i)%n]
		if db.healthy.Load() {
			return db
		}
	}
	return nil
}
func (p *readPool) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	db := p.pick()
	if db == nil {
		return p.DB.QueryContext(ctx, q, args...)
	}
	rows, err := db.pool.QueryContext(ctx, q, args...)
	if err != nil && ctx.Err() == nil && db.pool.Stats().OpenConnections == 0 {
		db.healthy.Store(false)
	}
	return rows, err
}
func (p *readPool) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	if db := p.pick(); db != nil {
		return db.pool.QueryRowContext(ctx, q, args...)
	}
	return p.DB.QueryRowContext(ctx, q, args...)
}
