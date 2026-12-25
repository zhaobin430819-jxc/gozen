package main

import (
	"os"

	"gozen.com/framework/cmd/app_bff/command"
)

func main() { os.Exit(command.Execute()) }
