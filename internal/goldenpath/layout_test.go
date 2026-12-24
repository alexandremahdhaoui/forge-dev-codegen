// Copyright 2024 Alexandre Mahdhaoui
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

package goldenpath_test

import (
	"slices"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
)

func TestTheListHoldsEveryDirectoryOfTheDecidedLayout(t *testing.T) {
	want := []string{
		"src/adapter", "src/adapter/NAME", "src/bin", "src/config", "src/controller",
		"src/driver", "src/driver/cli", "src/driver/grpc", "src/driver/lsp", "src/driver/rest",
		"src/driver/timer", "src/driver/tui", "src/driver/udp", "src/driver/NAME",
		"src/port", "src/types", "src/util",
	}

	var got []string

	for _, directory := range goldenpath.Directories {
		got = append(got, directory.Path)

		if directory.Holds == "" {
			t.Errorf("the entry %s does not say what the directory holds", directory.Path)
		}
	}

	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestADirectoryOfTheListIsInItsPlace(t *testing.T) {
	for _, directory := range []string{
		".", "e2e", "src", "src/adapter", "src/adapter/identity_client", "src/adapter/clipboard_system", "src/bin", "src/config",
		"src/controller", "src/driver", "src/driver/cli", "src/driver/timer", "src/driver/tray", "src/port", "src/types", "src/util",
		"src/bin/server",
	} {
		if fault := goldenpath.DirectoryFault(directory); fault != "" {
			t.Errorf("%s was refused: %s", directory, fault)
		}
	}
}

func TestAWrongDirectoryNamesTheRightPlace(t *testing.T) {
	for directory, want := range map[string]string{
		"src/cli":                "src/cli is not a directory of the layout, move its files to src/driver/cli",
		"src/rest":               "src/rest is not a directory of the layout, move its files to src/driver/rest",
		"src/core":               "src/core is not a directory of the layout, move each file to its layer, src holds only adapter, bin, config, controller, driver, port, types and util",
		"src/helpers":            "src/helpers is not a directory of the layout, move each file to its layer, src holds only adapter, bin, config, controller, driver, port, types and util",
		"src/driver/controller":  "src/driver/controller is not a directory of the layout, move its files to src/controller",
		"src/adapter/port":       "src/adapter/port is not a directory of the layout, move its files to src/port",
		"src/driver/cli/types":   "src/driver/cli/types is not a directory of the layout, move its files to src/types",
		"src/driver/cli/adapter": "src/driver/cli/adapter is not a directory of the layout, move its files to src/adapter",
		"src/driver/cli/wire":    "src/driver/cli/wire is not a directory of the layout, move its files to src/driver/cli",
		"src/adapter/disk/parts": "src/adapter/disk/parts is not a directory of the layout, move its files to src/adapter/disk",
		"src/controller/friends": "src/controller/friends is not a directory of the layout, move its files to src/controller",
		"src/util/text":          "src/util/text is not a directory of the layout, move its files to src/util",
	} {
		if got := goldenpath.DirectoryFault(directory); got != want {
			t.Errorf("%s\n got %q\nwant %q", directory, got, want)
		}
	}
}

func TestASpecFileHasOnePlace(t *testing.T) {
	for file, want := range map[string]string{
		"controllers.yaml":                "",
		"wiring.yaml":                     "",
		"src/driver/cli/cli.yaml":         "",
		"src/driver/lsp/lsp.yaml":         "",
		"src/driver/timer/timers.yaml":    "",
		"src/driver/tui/tui.yaml":         "",
		"e2e/cases.yaml":                  "",
		"config/other.yaml":               "",
		"src/controller/controllers.yaml": "src/controller/controllers.yaml is in the wrong place, move the file to controllers.yaml beside Cargo.toml",
		"src/cli/cli.yaml":                "src/cli/cli.yaml is in the wrong place, move the file to src/driver/cli/cli.yaml",
		"cli.yaml":                        "cli.yaml is in the wrong place, move the file to src/driver/cli/cli.yaml",
		"lsp.yaml":                        "lsp.yaml is in the wrong place, move the file to src/driver/lsp/lsp.yaml",
		"cases.yaml":                      "cases.yaml is in the wrong place, move the file to e2e/cases.yaml",
	} {
		if got := goldenpath.SpecFileFault(file); got != want {
			t.Errorf("%s\n got %q\nwant %q", file, got, want)
		}
	}
}
