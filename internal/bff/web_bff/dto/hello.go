package dto

// HelloRequest 定义网页端的问候请求，省略参数时由服务层填充默认值。
type HelloRequest struct {
	Name string `form:"name" validate:"omitempty,max=64" example:"Ada"`
	Lang string `form:"lang" validate:"omitempty,oneof=zh en" example:"en"`
}

// HelloPath 从路径中读取问候语言，与校验提示的语言相互独立。
type HelloPath struct {
	Lang string `uri:"lang" validate:"required,oneof=zh en" example:"en"`
}

// HelloForm 要求提交姓名，最多允许 64 个字符。
type HelloForm struct {
	Name string `form:"name" validate:"required,max=64" example:"Ada"`
}

// HelloResponse 是网页端独立的响应格式。
type HelloResponse struct {
	Name    string `json:"name"`
	Lang    string `json:"lang"`
	Message string `json:"message"`
}
