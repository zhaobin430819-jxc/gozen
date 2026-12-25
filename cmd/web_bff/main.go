package main

import (
	"os"

	"gozen.com/framework/cmd/web_bff/command"
)

func main() { os.Exit(command.Execute()) }
