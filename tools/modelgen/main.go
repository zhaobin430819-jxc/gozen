// 命令只读取指定数据库的表结构，可选生成模块内仓储。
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
	"gozen.com/framework/internal/pkg/codegen"
)

var identifier = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

func main() {
	name := flag.String("database", "default", "数据源名称")
	app := flag.String("app", "web_bff", "应用名称")
	env := flag.String("env", "dev", "配置环境")
	file := flag.String("config", "", "指定配置文件")
	tables := flag.String("tables", "", "表名列表，逗号分隔，留空表示全部")
	business := flag.String("module", "", "生成模型、查询和仓储的业务模块，留空保留按实例生成")
	flag.Parse()
	if err := generate(*name, *app, config.Options{File: *file, Env: *env}, *tables, *business); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate(name, app string, opts config.Options, tables, business string) (err error) {
	if business != "" {
		if err := codegen.CheckName(business); err != nil {
			return err
		}
	}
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
	if business != "" {
		return generateModule(db, business, names)
	}
	g := gen.NewGenerator(generatorConfig(filepath.Join("internal", "generated", name)))
	g.UseDB(db.ORM)
	for _, table := range names {
		g.ApplyBasic(g.GenerateModel(table))
	}
	g.Execute()
	return nil
}

func generatorConfig(root string) gen.Config {
	return gen.Config{
		OutPath: filepath.Join(root, "query"), ModelPkgPath: "model",
		FieldNullable: true, FieldWithIndexTag: true, FieldWithTypeTag: true,
		Mode: gen.WithDefaultQuery | gen.WithQueryInterface,
	}
}
