// bffname 包统一生成器与运行时的端名规则。
package bffname

import "regexp"

var pattern = regexp.MustCompile(`^[a-z][a-z0-9]*_bff$`)

func Valid(name string) bool { return pattern.MatchString(name) }
