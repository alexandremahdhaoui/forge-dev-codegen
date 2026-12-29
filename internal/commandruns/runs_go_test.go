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

package commandruns_test

import (
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexgo"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

func TestARunOfAGoProgramNeverLosesAnEditAndEndsBeforeOrAfterWhateverStopsIt(t *testing.T) {
	const module = "example.org/runs"

	table, err := portkinds.Embedded()
	if err != nil {
		t.Fatal(err)
	}

	declared := []portkinds.CommandPort{}
	for _, kind := range []string{"writeFile", "writeManagedFile", "removeOtherManagedFiles"} {
		declared = append(declared, portkinds.CommandPort{Kind: kind, Settings: map[string]string{"directory": "homeDir"}})
	}

	declared = append(declared,
		portkinds.CommandPort{Kind: "gitClone", Settings: map[string]string{"directory": "homeDir", "program": "git"}},
		portkinds.CommandPort{Kind: "gitMoveBranch", Settings: map[string]string{"program": "git", "repository": "repository"}},
		portkinds.CommandPort{Kind: "gitPush", Settings: map[string]string{"program": "git", "repository": "repository"}},
		portkinds.CommandPort{Kind: "readCronTable", Settings: map[string]string{"program": "crontab"}},
		portkinds.CommandPort{Kind: "writeCronTable", Settings: map[string]string{"program": "crontab"}},
		portkinds.CommandPort{Kind: "runProgram", Settings: map[string]string{"program": "shell"}},
	)

	ports, err := table.ResolveCommands(portkinds.Go, portkinds.CommandCell{
		Tool: "sample-tool",
		Parameters: []portkinds.Parameter{
			{Name: "crontab", Format: cellmanifest.FormatProgram},
			{Name: "git", Format: cellmanifest.FormatProgram},
			{Name: "homeDir", Format: cellmanifest.FormatDirectory},
			{Name: "repository", Format: cellmanifest.FormatDirectory},
			{Name: "shell", Format: cellmanifest.FormatProgram},
		},
		Commands: []portkinds.Command{{Name: "sample", Ports: declared}},
	})
	if err != nil {
		t.Fatal(err)
	}

	files, err := ports.WithSteps().GoFiles(portkinds.GoProgram{Header: toolHeader, Module: module})
	if err != nil {
		t.Fatal(err)
	}

	texts, err := hexgo.Texts()
	if err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	goprogramtest.WriteModule(t, root, "../../demo/desk", module)
	goprogramtest.Write(t, root, texts.Path, texts.Content)
	goprogramtest.Write(t, root, "internal/adapter/runadapter/steps.go", goprogramtest.Read(t, "testdata/gotool", "steps.go"))

	for _, file := range []string{"clone_test.go", "cron_test.go", "move_test.go", "push_test.go", "runs_test.go"} {
		goprogramtest.Write(t, root, file, goprogramtest.Read(t, "testdata/gotool", file))
	}

	for _, file := range files {
		goprogramtest.Write(t, root, file.Origin, file.Content)
	}

	goprogramtest.Go(t, root, "vet", "./...")
	goprogramtest.Go(t, root, "test", "-parallel", "16", "-timeout", "20m", ".")
}
