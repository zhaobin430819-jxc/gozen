package config

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

type MySQL struct {
	Replicas                                             []string
	Host, Username, Database, Charset, Loc               string
	Port                                                 int
	ParseTime                                            bool
	Required                                             *bool
	Enabled                                              bool
	DialTimeout, ReadTimeout, WriteTimeout, QueryTimeout time.Duration
	DSN                                                  string `mapstructure:"-"`
	MaxOpen, MaxIdle                                     int
	ConnMaxLifetime, ConnMaxIdleTime, SlowThreshold      time.Duration
}

func mysqlDefaults() map[string]any {
	return map[string]any{
		"mysql.replicas":        []string{},
		"mysql.host":            "127.0.0.1",
		"mysql.port":            3306,
		"mysql.username":        "",
		"mysql.database":        "",
		"mysql.charset":         "utf8mb4",
		"mysql.parseTime":       true,
		"mysql.loc":             "Local",
		"mysql.required":        true,
		"mysql.enabled":         true,
		"mysql.dialTimeout":     "3s",
		"mysql.readTimeout":     "5s",
		"mysql.writeTimeout":    "5s",
		"mysql.queryTimeout":    "3s",
		"mysql.maxOpen":         25,
		"mysql.maxIdle":         5,
		"mysql.connMaxLifetime": "30m",
		"mysql.connMaxIdleTime": "5m",
		"mysql.slowThreshold":   "200ms",
	}
}

func (m MySQL) validate() error {
	if !m.Enabled {
		return nil
	}
	for k, v := range map[string]time.Duration{
		"mysql.dialTimeout":     m.DialTimeout,
		"mysql.readTimeout":     m.ReadTimeout,
		"mysql.writeTimeout":    m.WriteTimeout,
		"mysql.queryTimeout":    m.QueryTimeout,
		"mysql.connMaxLifetime": m.ConnMaxLifetime,
		"mysql.connMaxIdleTime": m.ConnMaxIdleTime,
		"mysql.slowThreshold":   m.SlowThreshold,
	} {
		if v <= 0 {
			return fmt.Errorf("%s must be positive", k)
		}
	}

	if m.DSN == "" {
		return errors.New("MYSQL_DSN is required")
	}
	db, err := mysql.ParseDSN(m.DSN)
	if err != nil || db.DBName == "" {
		return errors.New("invalid MYSQL_DSN or missing database name")
	}
	if m.MaxOpen <= 0 || m.MaxIdle < 0 || m.MaxIdle > m.MaxOpen {
		return errors.New("invalid mysql.maxOpen/maxIdle")
	}

	return nil
}

func (m MySQL) password() (string, bool) {
	if dsn, err := mysql.ParseDSN(m.DSN); err == nil {
		return dsn.Passwd, true
	}
	return "", false
}

var charsetName = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)

func (m MySQL) connectionString(password string) (string, error) {
	if m.Username == "" || m.Database == "" {
		return "", errors.New("set MYSQL_DSN or mysql.username and mysql.database")
	}
	addr := net.JoinHostPort(m.Host, strconv.Itoa(m.Port))
	if !validAddr(addr, false) || strings.ContainsAny(m.Host, "()@?#") || strings.ContainsAny(m.Username, ":@") || !charsetName.MatchString(m.Charset) || m.Loc == "" {
		return "", errors.New("invalid mysql host, port, username, charset or loc")
	}
	loc, err := time.LoadLocation(m.Loc)
	if err != nil {
		return "", errors.New("invalid mysql.loc")
	}
	d := mysql.NewConfig()
	d.User, d.Passwd, d.Net, d.Addr, d.DBName = m.Username, password, "tcp", addr, m.Database
	d.Params = map[string]string{"charset": m.Charset}
	d.ParseTime, d.Loc = m.ParseTime, loc
	return d.FormatDSN(), nil
}
