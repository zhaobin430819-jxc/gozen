package hellomysql

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gozen.com/framework/internal/infra/database"
	"gozen.com/framework/internal/module/hello/model"
)

// MySQL 演示如何在业务模块外实现模板仓储。
type MySQL struct{ db *database.Database }

func NewMySQL(db *database.Database) *MySQL { return &MySQL{db: db} }

func (r *MySQL) FindByLang(ctx context.Context, lang string) (model.Template, bool, error) {
	var row model.Template
	ctx, cancel := context.WithTimeout(ctx, r.db.QueryTimeout)
	defer cancel()
	err := r.db.Session(ctx).Table("hello_templates").Where("lang = ?", lang).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Template{}, false, nil
	}
	if err != nil {
		return model.Template{}, false, err
	}
	return row, true, nil
}
