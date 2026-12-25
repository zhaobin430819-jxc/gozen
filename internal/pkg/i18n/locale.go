package i18n

import "golang.org/x/text/language"

// Locale 按语言权重选择受支持的语言，未匹配时使用中文。
func Locale(header string) string {
	tags, _, _ := language.ParseAcceptLanguage(header)
	for _, tag := range tags {
		base, _, _ := tag.Raw()
		switch base.String() {
		case "en", "zh":
			return base.String()
		}
	}
	return "zh"
}
