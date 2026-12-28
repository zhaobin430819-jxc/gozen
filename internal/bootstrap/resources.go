package bootstrap

import (
	"errors"

	"gozen.com/framework/internal/bootstrap/providers"
)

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

// ErrUnavailable 表示组件尚未就绪、探测失败或应用正在关闭。
var ErrUnavailable = errors.New("component unavailable")

// Use 在回调期间借用组件。回调应遵守请求时限，不得保留组件或调用资源集合的 Close。
type Use[T any] func(func(T) error) error

// Bind 在组装时绑定已注册的组件，名称或接口不匹配返回 false。
// 每次调用都读取最新状态，可选组件通过首次健康检查后才可用。
func Bind[T any](r *Resources, name string) (Use[T], bool) {
	e := r.entries[name]
	if e == nil {
		return nil, false
	}
	item, ok := e.item.(T)
	if !ok {
		return nil, false
	}
	return func(fn func(T) error) error {
		if !r.begin() {
			return ErrUnavailable
		}
		defer r.workers.Done()
		switch e.state.Load() {
		case "running", "healthy":
			return fn(item)
		default:
			return ErrUnavailable
		}
	}, true
}
