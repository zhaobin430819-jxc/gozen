package dto

import "gozen.com/framework/internal/pkg/validator"

// ValidationMessages 定义移动端的校验提示。
func (HelloRequest) ValidationMessages() validator.Messages {
	return validator.Messages{
		"name.max": {ZH: "姓名不能超过 {param} 个字符", EN: "Name must not exceed {param} characters"},
		"lang":     {ZH: "问候语言只支持 zh 或 en", EN: "Greeting language must be zh or en"},
	}
}
