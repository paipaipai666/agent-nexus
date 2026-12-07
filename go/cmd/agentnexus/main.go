package main

import (
	"os"

	"agentnexus/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
