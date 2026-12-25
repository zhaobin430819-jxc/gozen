package app

import (
	"gozen.com/framework/internal/bff/web_bff/router"
	"gozen.com/framework/internal/config"
)

func NewWebBFF(opts config.Options) (*Application, error) {
	return newApplication("web_bff", opts, router.New)
}
