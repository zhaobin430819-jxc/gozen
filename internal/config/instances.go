package config

import (
	"fmt"
	"maps"
	"os"
	"regexp"
	"strings"

	"github.com/spf13/viper"
)

var instanceName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// normalize 将命名配置的 default 映射到旧字段，其余实例保持独立的默认值和凭据。
func normalize(src *viper.Viper, name, prefix string, refs secretRefs) (*viper.Viper, error) {
	data := src.AllSettings()
	values := defaults(name)
	if src.IsSet("mysqlinstances") || src.IsSet("redisinstances") || src.IsSet("httpclientinstances") {
		return nil, fmt.Errorf("use nested instances")
	}

	for kind, base := range map[string]map[string]any{"mysql": mysqlDefaults(), "redis": redisDefaults(), "httpClient": clientDefaults()} {
		block := src.GetStringMap(kind)
		key := strings.ToLower(kind)
		named := false
		for _, value := range block {
			if _, ok := value.(map[string]any); ok {
				named = true
			}
		}
		if !named {
			if err := refs.extract(kind, "default", block); err != nil {
				return nil, err
			}
			if _, ok := data[key].(map[string]any); ok {
				data[key] = block
			}
			continue
		}
		primary := map[string]any{"enabled": false}
		if key == "httpclient" {
			primary = map[string]any{}
		}
		extra := map[string]any{}
		for id, item := range block {
			fields, ok := item.(map[string]any)
			if !ok || !instanceName.MatchString(id) {
				return nil, fmt.Errorf("invalid or mixed %s instances", kind)
			}
			if err := refs.extract(kind, id, fields); err != nil {
				return nil, err
			}
			if id == "default" {
				primary = fields
				continue
			}
			extra[id] = fields
			for k, value := range base {
				values[kind+"instances."+id+"."+strings.TrimPrefix(k, kind+".")] = value
			}
		}
		data[key] = primary
		data[key+"instances"] = extra
	}
	v := viper.New()
	if err := v.MergeConfigMap(data); err != nil {
		return nil, err
	}
	if err := bind(v, values, prefix, false); err != nil {
		return nil, err
	}
	return v, nil
}

type secretRefs map[string]string

func (refs secretRefs) extract(kind, id string, fields map[string]any) error {
	if kind == "httpClient" {
		return nil
	}
	for _, field := range []string{"password", "dsn"} {
		value, ok := fields[field]
		if !ok || (kind == "redis" && field == "dsn") {
			continue
		}
		ref, err := secretReference(value)
		if err != nil {
			return fmt.Errorf("%s.%s.%s: %w", kind, id, field, err)
		}
		refs[kind+"."+id+"."+field] = ref
		delete(fields, field)
	}
	return nil
}

func (refs secretRefs) resolve(prefix, kind, id, field string) (string, error) {
	key := kind + "_"
	if id != "default" {
		key += id + "_"
	}
	if value := os.Getenv(prefix + strings.ToUpper(key+field)); value != "" {
		return value, nil
	}
	return expandString(refs[kind+"."+id+"."+field])
}

func (c *Config) credentials(prefix string, refs secretRefs) error {
	for id, m := range c.Databases() {
		if !m.Enabled {
			continue
		}
		dsn, err := refs.resolve(prefix, "mysql", id, "dsn")
		if err != nil {
			return err
		}
		if dsn == "" {
			password, err := refs.resolve(prefix, "mysql", id, "password")
			if err != nil {
				return err
			}
			dsn, err = m.connectionString(password)
			if err != nil {
				return fmt.Errorf("mysql.%s: %w", id, err)
			}
		}
		m.DSN = dsn
		if id == "default" {
			c.MySQL = m
		} else {
			c.MySQLInstances[id] = m
		}
	}
	for id, r := range c.RedisServers() {
		if !r.Enabled {
			continue
		}
		password, err := refs.resolve(prefix, "redis", id, "password")
		if err != nil {
			return err
		}
		r.Password = password
		if id == "default" {
			c.Redis = r
		} else {
			c.RedisInstances[id] = r
		}
	}
	return nil
}

func (c Config) Databases() map[string]MySQL {
	all := map[string]MySQL{"default": c.MySQL}
	maps.Copy(all, c.MySQLInstances)
	return all
}
func (c Config) RedisServers() map[string]Redis {
	all := map[string]Redis{"default": c.Redis}
	maps.Copy(all, c.RedisInstances)
	return all
}
