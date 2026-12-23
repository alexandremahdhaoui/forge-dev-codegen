package main

import (
	"context"
	"fmt"
	"os"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/layercheck"
)

func NewCLIHandlers() CLIHandlers {
	return CLIHandlers{File: checkFile}
}

func checkFile(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "rust-check: the command file needs exactly one path")

		return 2
	}

	if err := layercheck.PrintMessages(context.Background(), args[0], os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "rust-check: %v\n", err)

		return 1
	}

	return 0
}
