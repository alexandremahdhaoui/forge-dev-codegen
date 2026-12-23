package main

import (
	"fmt"
	"os"
)

func NewCLIHandlers() CLIHandlers {
	return CLIHandlers{
		Config: func(args []string) int {
			cfg, err := LoadDemoCliConfiggenConfig(args)
			if err != nil {
				fmt.Fprintf(os.Stderr, "demo-cli-configgen: resolving config: %v\n", err)

				return 1
			}

			out, err := cfg.JSON()
			if err != nil {
				fmt.Fprintf(os.Stderr, "demo-cli-configgen: rendering config: %v\n", err)

				return 1
			}

			fmt.Println(out)

			return 0
		},
	}
}
