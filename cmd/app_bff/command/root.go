package command

import (
	"github.com/spf13/cobra"
	"gozen.com/framework/internal/app"
	"gozen.com/framework/internal/pkg/appcli"
)

func New() *cobra.Command { return appcli.New("app_bff", app.NewAppBFF) }

func Execute() int { return appcli.Execute(New()) }
