// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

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
