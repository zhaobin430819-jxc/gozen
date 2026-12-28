package bootstrap

import "context"

// Component 按注册顺序启动，启动失败时自身负责清理未完成的资源。
type Component interface {
	Name() string
	Start(context.Context) error
	Health(context.Context) error
	Close(context.Context) error
}

// Factory 在内置资源完成初始化后构造扩展组件，每个应用实例单独创建。
type Factory func(*Resources) Component

// Provider 声明组件的前置依赖。DependsOn 只保证启动尝试的顺序，可选依赖仍可能离线。
type Provider struct {
	Name      string
	DependsOn []string
	Factory   Factory
	Required  *bool
	// RejectStartError 指定不可通过重试恢复的配置或初始化错误。
	RejectStartError func(error) bool
}
