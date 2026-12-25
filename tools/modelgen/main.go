// 命令仅连接指定的数据库，生成代码独立于业务模型。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gorm.io/gen"
	"gozen.com/framework/internal/config"
	"gozen.com/framework/internal/infra/database"
)

var identifier = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

func main() {
	name := flag.String("database", "default", "数据源名称")
	app := flag.String("app", "web_bff", "应用名称")
	env := flag.String("env", "dev", "配置环境")
	file := flag.String("config", "", "指定配置文件")
	tables := flag.String("tables", "", "表名列表，逗号分隔，留空表示全部")
	flag.Parse()
	if err := generate(*name, *app, config.Options{File: *file, Env: *env}, *tables); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func generate(name, app string, opts config.Options, tables string) (err error) {
	c, err := config.Load(app, opts)
	if err != nil {
		return err
	}
	cfg, ok := c.Databases()[name]
	if !ok || !cfg.Enabled || !identifier.MatchString(name) {
		return errors.New("unknown or disabled database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), c.Server.StartupTimeout)
	defer cancel()
	db, err := database.New(ctx, cfg, slog.Default())
	if err != nil {
		return err
	}
	defer db.Close()
	defer func() {
		if recover() != nil {
			err = errors.New("model generation failed")
		}
	}()
	var names []string
	if tables == "" {
		names, err = db.ORM.Migrator().GetTables()
		if err != nil {
			return err
		}
	} else {
		names = strings.Split(tables, ",")
	}
	if len(names) == 0 {
		return errors.New("no tables found")
	}
	for _, table := range names {
		if !identifier.MatchString(table) {
			return fmt.Errorf("invalid table name %q", table)
		}
	}
	root := filepath.Join("internal", "generated", name)
	g := gen.NewGenerator(gen.Config{OutPath: filepath.Join(root, "query"), ModelPkgPath: "model", FieldNullable: true, FieldWithIndexTag: true, FieldWithTypeTag: true, Mode: gen.WithDefaultQuery | gen.WithQueryInterface})
	g.UseDB(db.ORM)
	for _, table := range names {
		g.ApplyBasic(g.GenerateModel(table))
	}
	g.Execute()
	return nil
}
