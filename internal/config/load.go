package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gozen.com/framework/internal/pkg/bffname"
)

type Options struct{ File, Env string }

func Load(name string, opts Options) (Config, error) {
	return load(name, opts, false)
}

// LoadRuntime 仅解析管理进程所需的配置，不要求数据库凭据。
func LoadRuntime(name string, opts Options) (Config, error) {
	return load(name, opts, true)
}

func load(name string, opts Options, runtimeOnly bool) (Config, error) {
	var c Config
	if !bffname.Valid(name) {
		return c, errors.New("invalid BFF name")
	}
	prefix := strings.ToUpper(name) + "_"
	env := opts.Env
	if env == "" {
		env = os.Getenv(prefix + "ENV")
	}
	if env != "" && !validEnv(env) {
		return c, errors.New("invalid env")
	}
	file := opts.File
	if file == "" {
		file = os.Getenv(prefix + "CONFIG")
	}
	if file == "" {
		selected := env
		if selected == "" {
			selected = "local"
		}
		file = filepath.Join("configs", name, selected+".yaml")
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return c, err
	}
	v, err := readFiles(abs, map[string]bool{}, !runtimeOnly)
	if err != nil {
		return c, err
	}
	refs := secretRefs{}
	if runtimeOnly {
		err = bind(v, defaults(name), prefix, true)
	} else {
		v, err = normalize(v, name, prefix, refs)
	}
	if err != nil {
		return c, err
	}

	if env != "" {
		v.Set("env", env)
	}
	if runtimeOnly {
		var subset struct {
			Runtime Runtime
			Health  struct{ Timeout, CloseTimeout time.Duration }
			Server  struct{ ShutdownTimeout time.Duration }
		}
		err = v.Unmarshal(&subset)
		c.Runtime = subset.Runtime
		c.Health.Timeout, c.Health.CloseTimeout = subset.Health.Timeout, subset.Health.CloseTimeout
		c.Server.ShutdownTimeout = subset.Server.ShutdownTimeout
	} else {
		err = v.UnmarshalExact(&c)
	}
	if err != nil {
		return c, fmt.Errorf("invalid configuration in %s: %w", abs, err)
	}
	c.File = abs
	if !runtimeOnly {
		if err = c.credentials(prefix, refs); err != nil {
			return Config{}, err
		}
	}
	c.Log.resolveFormat(c.Env)
	if err := c.Runtime.resolve(name, abs, c.stopBudget()); err != nil {
		return Config{}, err
	}
	if runtimeOnly {
		err = c.Runtime.validate(c.File, c.stopBudget())
	} else {
		err = c.Validate()
	}
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", abs, err)
	}
	return c, nil
}
