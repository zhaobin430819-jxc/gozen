package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/viper"
)

// FileOptions 指定自定义文件的默认值和独立环境变量前缀。
type FileOptions struct {
	Defaults  map[string]any
	EnvPrefix string
}

// LoadFile 加载独立配置，支持相对当前文件的 includes，最终调用目标的 Validate 方法。
func LoadFile(path string, dst any, options ...FileOptions) error {
	var opts FileOptions
	if len(options) > 1 {
		return errors.New("only one FileOptions is allowed")
	}
	if len(options) == 1 {
		opts = options[0]
	}
	v, err := readFiles(path, map[string]bool{})
	if err != nil {
		return err
	}
	if err = bind(v, opts.Defaults, opts.EnvPrefix, false); err != nil {
		return err
	}
	if err = v.UnmarshalExact(dst); err != nil {
		return fmt.Errorf("invalid custom configuration in %s: %w", path, err)
	}
	if check, ok := dst.(interface{ Validate() error }); ok {
		return check.Validate()
	}
	return nil
}

// readFiles 从左到右合并公共文件，当前文件拥有最高文件优先级。
func readFiles(path string, active map[string]bool) (*viper.Viper, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if active[abs] || len(active) >= 32 {
		return nil, fmt.Errorf("recursive or too deep includes: %s", abs)
	}
	active[abs] = true
	defer delete(active, abs)
	src := viper.New()
	src.SetConfigFile(abs)
	src.SetConfigType("yaml")
	if err = src.ReadInConfig(); err != nil {
		var pe *os.PathError
		if errors.As(err, &pe) {
			return nil, pe
		}
		return nil, fmt.Errorf("cannot parse YAML in %s", abs)
	}
	data := src.AllSettings()
	raw, ok := data["includes"]
	if !ok {
		return src, nil
	}
	delete(data, "includes")
	files, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("includes must be a list in %s", abs)
	}
	out := viper.New()
	for _, item := range files {
		p, ok := item.(string)
		if !ok || p == "" {
			return nil, fmt.Errorf("invalid include in %s", abs)
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(filepath.Dir(abs), p)
		}
		child, err := readFiles(p, active)
		if err != nil {
			return nil, err
		}
		if err = out.MergeConfigMap(child.AllSettings()); err != nil {
			return nil, err
		}
	}
	return out, out.MergeConfigMap(data)
}

var wordBoundary = regexp.MustCompile(`([a-z0-9])([A-Z])`)

func bind(v *viper.Viper, values map[string]any, prefix string, runtimeOnly bool) error {
	overridden := map[string]bool{}
	for k, val := range values {
		v.SetDefault(k, val)
		if prefix == "" {
			continue
		}
		key := strings.ToUpper(strings.ReplaceAll(wordBoundary.ReplaceAllString(k, "${1}_${2}"), ".", "_"))
		if strings.HasPrefix(key, "HTTP_CLIENTINSTANCES_") || strings.HasPrefix(key, "MYSQLINSTANCES_") || strings.HasPrefix(key, "REDISINSTANCES_") {
			key = strings.Replace(key, "INSTANCES_", "_", 1)
		}
		envKey := strings.TrimSuffix(prefix, "_") + "_" + key
		overridden[strings.ToLower(k)] = os.Getenv(envKey) != ""
		if err := v.BindEnv(k, envKey); err != nil {
			return err
		}
	}
	return expandFile(v, runtimeOnly, overridden)
}
