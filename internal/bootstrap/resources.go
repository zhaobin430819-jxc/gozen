package bootstrap

import "gozen.com/framework/internal/bootstrap/providers"

// Resources 由应用实例独立持有，资源仅在组装期间注册。
type Resources struct {
	providers.Resources
	*lifecycle
}

// Lookup 只在组装时取已启动的组件，调用方指定自己需要的接口。
func Lookup[T any](r *Resources, name string) (T, bool) {
	entry := r.entries[name]
	if entry == nil || !entry.started.Load() {
		var zero T
		return zero, false
	}
	item, ok := entry.item.(T)
	return item, ok
}
