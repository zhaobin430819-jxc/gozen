package app

import (
	"gozen.com/framework/internal/bff/app_bff/router"
	"gozen.com/framework/internal/config"
)

func NewAppBFF(opts config.Options) (*Application, error) {
	return newApplication("app_bff", opts, router.New)
}
