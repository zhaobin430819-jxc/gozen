package dto

// HelloRequest 定义移动端的问候请求，省略参数时由服务层填充默认值。
type HelloRequest struct {
	Name string `json:"name" validate:"omitempty,max=64" example:"Ada"`
	Lang string `json:"lang" validate:"omitempty,oneof=zh en" example:"en"`
}

// HelloResponse 是移动端独立的响应格式。
type HelloResponse struct {
	Message string `json:"message"`
}
