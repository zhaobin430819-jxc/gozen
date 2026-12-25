package dto

// GreetInput 是各端调用问候服务时使用的进程内参数。
type GreetInput struct {
	Name string
	Lang string
}

// Greeting 只包含业务结果，不携带数据库字段或 HTTP 标签。
type Greeting struct {
	Name    string
	Lang    string
	Message string
}
