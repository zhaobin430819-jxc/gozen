package helloerror

import (
	"errors"
	hello "gozen.com/framework/internal/module/hello/service"
	"gozen.com/framework/internal/pkg/errcode"
	"net/http"
)

// Map 统一两端的问候模块错误契约。
func Map(err error) error {
	if errors.Is(err, hello.ErrTemplateNotFound) {
		return errcode.Business(40401, errcode.Definition{HTTPStatus: http.StatusNotFound, Msg: "问候模板不存在", EN: "Greeting template not found"}, err)
	}
	return err
}
