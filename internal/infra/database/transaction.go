package database

import (
	"context"
	"gorm.io/gorm"
)

type transactionKey struct{ db *Database }

// Session 仅复用同一个数据库实例在当前上下文中开启的事务。
func (d *Database) Session(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(transactionKey{d}).(*gorm.DB); ok {
		return tx.WithContext(ctx)
	}
	return d.ORM.WithContext(ctx)
}

// WithinTransaction 由业务服务划定事务边界，回调中的仓储必须使用传入的上下文。
func (d *Database) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return d.Session(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(context.WithValue(ctx, transactionKey{d}, tx))
	})
}
