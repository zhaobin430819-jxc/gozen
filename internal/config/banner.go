package config

// Banner 控制启动横幅，内容由项目根目录的 banner.txt 提供。
type Banner struct {
	Enabled bool
}

// BannerDefaults 让 BFF 和后台任务共用相同的开关和默认值。
func BannerDefaults() map[string]any {
	return map[string]any{"banner.enabled": true}
}
