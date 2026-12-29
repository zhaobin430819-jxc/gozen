package errcode

import "net/http"

type Code int

const (
	OK               Code = 0
	InvalidParams    Code = 40000
	Unauthorized     Code = 40100
	Duplicate        Code = 40900
	TooManyRequests  Code = 42900
	NotFound         Code = 40400
	BodyTooLarge     Code = 41300
	Timeout          Code = 50400
	MethodNotAllowed Code = 40500
	Internal         Code = 50000
	Unavailable      Code = 50300
)

type Definition struct {
	HTTPStatus int
	Msg, EN    string
}

func (code Code) Definition() Definition {
	switch code {
	case OK:
		return Definition{http.StatusOK, "success", "success"}
	case InvalidParams:
		return Definition{http.StatusBadRequest, "参数校验失败", "Parameter validation failed"}
	case Unauthorized:
		return Definition{http.StatusUnauthorized, "会话无效或已过期", "Invalid or expired session"}
	case Duplicate:
		return Definition{http.StatusConflict, "请勿重复提交", "Duplicate request"}
	case TooManyRequests:
		return Definition{http.StatusTooManyRequests, "请求过于频繁", "Too many requests"}
	case NotFound:
		return Definition{http.StatusNotFound, "接口不存在", "Not found"}
	case BodyTooLarge:
		return Definition{http.StatusRequestEntityTooLarge, "请求体过大", "Request body too large"}
	case Timeout:
		return Definition{http.StatusGatewayTimeout, "请求处理超时", "Request timed out"}
	case MethodNotAllowed:
		return Definition{http.StatusMethodNotAllowed, "请求方法不允许", "Method not allowed"}
	case Unavailable:
		return Definition{http.StatusServiceUnavailable, "服务暂不可用", "Service unavailable"}
	default:
		return Definition{http.StatusInternalServerError, "服务器内部错误", "Internal server error"}
	}
}

type AppError struct {
	Code       Code
	cause      error
	definition *Definition
}

// Business 保留业务码及多语言文案，仅允许业务层声明客户端错误。
func Business(code Code, d Definition, cause error) *AppError {
	if code <= 0 || d.HTTPStatus < 400 || d.HTTPStatus >= 500 {
		return New(Internal, cause)
	}
	return &AppError{Code: code, cause: cause, definition: &d}
}
func (e *AppError) Definition() Definition {
	if e.definition != nil {
		return *e.definition
	}
	return e.Code.Definition()
}

func New(code Code, cause error) *AppError { return &AppError{Code: code, cause: cause} }

func (e *AppError) Error() string {
	if e.cause != nil {
		return e.Definition().Msg + ": " + e.cause.Error()
	}
	return e.Definition().Msg
}

func (e *AppError) Unwrap() error { return e.cause }
