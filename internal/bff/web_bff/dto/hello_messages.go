package dto

import "gozen.com/framework/internal/pkg/validator"

// ValidationMessages 使用接口对外的字段名，未指定规则的提示适用于该字段的所有规则。
func (HelloRequest) ValidationMessages() validator.Messages {
	return validator.Messages{
		"name.max": nameTooLong(),
		"lang":     {ZH: "问候语言只支持 zh 或 en", EN: "Greeting language must be zh or en"},
	}
}

func (HelloPath) ValidationMessages() validator.Messages {
	return validator.Messages{
		"lang.oneof": {ZH: "路径中的语言只支持 zh 或 en", EN: "Path language must be zh or en"},
	}
}

func (HelloForm) ValidationMessages() validator.Messages {
	return validator.Messages{
		"name.required": {ZH: "请填写姓名", EN: "Please enter your name"},
		"name.max":      nameTooLong(),
	}
}

func nameTooLong() validator.Message {
	return validator.Message{ZH: "姓名不能超过 {param} 个字符", EN: "Name must not exceed {param} characters"}
}
