package config

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/spf13/viper"
)

var placeholder = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z_0-9]*)(?::([-?])([^{}]*))?\}`)

func expandString(s string) (string, error) {
	var err error
	result := placeholder.ReplaceAllStringFunc(s, func(raw string) string {
		m := placeholder.FindStringSubmatch(raw)
		if value := os.Getenv(m[1]); value != "" {
			return value
		}
		switch m[2] {
		case "-":
			return m[3]
		case "?":
			if err == nil {
				err = fmt.Errorf("missing environment variable %s: %s", m[1], m[3])
			}
		}
		return ""
	})
	return result, err
}

func expandValue(value any) (any, error) {
	switch v := value.(type) {
	case string:
		return expandString(v)
	case []any:
		for i, item := range v {
			x, err := expandValue(item)
			if err != nil {
				return nil, err
			}
			v[i] = x
		}
	case map[string]any:
		for k, item := range v {
			x, err := expandValue(item)
			if err != nil {
				return nil, err
			}
			v[k] = x
		}
	}
	return value, nil
}

// 文件合并后只展开一次，直接绑定的环境变量保持原值。
func expandFile(v *viper.Viper, runtimeOnly bool, overridden map[string]bool) error {
	for _, key := range v.AllKeys() {
		if overridden[key] || !v.InConfig(key) {
			continue
		}
		if runtimeOnly && !strings.HasPrefix(key, "runtime.") {
			switch key {
			case "server.shutdowntimeout", "health.timeout", "health.closetimeout":
			default:
				continue
			}
		}
		value, err := expandValue(v.Get(key))
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		v.Set(key, value)
	}
	return nil
}

// 密码和完整连接串只允许引用单个环境变量，禁止在文件中写入默认密码。
func secretReference(value any) (string, error) {
	s, ok := value.(string)
	m := placeholder.FindStringSubmatch(s)
	if !ok || m == nil || m[0] != s || m[2] == "-" {
		return "", fmt.Errorf("credential requires environment variable reference")
	}
	return s, nil
}
