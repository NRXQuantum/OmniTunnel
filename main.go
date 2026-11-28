package main

import (
	"os"

	"github.com/omnitunnel/omnitunnel/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
