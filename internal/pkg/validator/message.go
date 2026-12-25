package validator

import (
	"strings"

	ut "github.com/go-playground/universal-translator"
	validate "github.com/go-playground/validator/v10"
)

// Message 保存同一校验提示的中英文文案。
type Message struct {
	ZH string
	EN string
}

// Messages 按对外字段路径或“字段路径.规则”查找，数组下标统一写成 []。
type Messages map[string]Message

// 只有需要自定义提示的请求 DTO 才需要实现此接口。
type messageProvider interface {
	ValidationMessages() Messages
}

func (m Message) text(lang string) string {
	if lang == "en" {
		return m.EN
	}
	return m.ZH
}

// 同一语言优先使用规则提示，其次使用字段提示，最后使用内置翻译。
func (m Messages) format(key string, f validate.FieldError, tr ut.Translator) string {
	lang := tr.Locale()
	msg := m[key+"."+f.Tag()].text(lang)
	if msg == "" {
		msg = m[key].text(lang)
	}
	if msg != "" {
		return strings.NewReplacer("{field}", f.Field(), "{param}", f.Param()).Replace(msg)
	}
	if text := f.Translate(tr); text != f.Error() {
		return text
	}
	if lang == "en" {
		return f.Field() + " is invalid"
	}
	return f.Field() + "格式错误"
}
