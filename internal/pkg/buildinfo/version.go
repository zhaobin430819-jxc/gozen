package buildinfo

// 发布时通过链接参数注入，直接运行源码时保留开发标识。
var (
	Version = "dev"
	Commit  = "unknown"
	BuiltAt = "unknown"
)
