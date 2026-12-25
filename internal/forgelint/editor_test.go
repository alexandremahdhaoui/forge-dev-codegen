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

package forgelint_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/forgelint"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

func menuWith(t *testing.T, without, instead string) string {
	t.Helper()

	root := programtest.CopyFiles(t, "../../demo/lsp-rust", program, commands, cases, "src/driver/cli/forge-dev.yaml", loader,
		"src/driver/lsp/lsp.yaml", "src/driver/lsp/forge-dev.yaml", "src/driver/lsp/zz_generated_cell.yaml", "src/controller/menu_controller.rs", "forge-dev.yaml", "api/menu.v1.yaml")

	if without != "" {
		programtest.Change(t, root, cases, without, instead)
	}

	return root
}

func TestTheDemoServerHasACaseForEachEventAndEachAction(t *testing.T) {
	if findings := gapsOf(t, menuWith(t, "", "")); len(findings) != 0 {
		t.Fatalf("the demo server has gaps: %+v", findings)
	}
}

func TestAFormatWithoutACaseIsReportedWithACaseThatClosesTheGap(t *testing.T) {
	for format, test := range map[string]struct{ without, instead, place string }{
		"json":  {"    - --output=json\n", "", "src/driver/cli/cli.yaml:22:11"},
		"yaml":  {"    - --output=yaml\n", "    - --output=json\n", "src/driver/cli/cli.yaml:25:11"},
		"table": {"  run:\n    - dishes\n  expect:\n", "  run:\n    - dishes\n    - --output=name\n  expect:\n", "src/driver/cli/cli.yaml:24:11"},
	} {
		root := menuWith(t, test.without, test.instead)
		findings := gapsOf(t, root)

		want := "no case proves the value " + format + " of the parameter output of the command dishes\n"
		if len(findings) != 1 || findings[0].Path != test.place || !strings.HasPrefix(findings[0].Message, want) {
			t.Errorf("wanted one gap at %s that says %q, got %+v", test.place, want, findings)

			continue
		}

		_, example, _ := strings.Cut(findings[0].Message, ":\n\n")
		programtest.Write(t, root, cases, programtest.Read(t, root, cases)+openPart.ReplaceAllString(example, "a"))

		if left := gapsOf(t, root); len(left) != 0 {
			t.Errorf("the example for %s closes no gap: %+v\n%s", format, left, example)
		}
	}
}

func TestAnEventOrAnActionWithoutACaseIsReportedWithACaseThatClosesTheGap(t *testing.T) {
	const act = "    - act: openSource\n      opens: menuDir/menu.yaml:1:1-1\n"

	for name, test := range map[string]struct {
		without, instead, place, what string
	}{
		"an action that no step runs": {act, "", "src/driver/lsp/lsp.yaml:34:7", "action openSource of the document copy"},
		"an action that opens nothing": {
			act, "    - act: openSource\n      message: the copy has no source\n",
			"src/driver/lsp/lsp.yaml:34:7", "action openSource of the document copy",
		},
		"a check whose finding is missing": {
			"        - '1:1-1 copy: this file is a copy, change menu.yaml'\n", "        - '1:1-1 lint-failed: the lint failed'\n",
			"src/driver/lsp/lsp.yaml:32:7", "event lint of the document copy",
		},
		"a slow check that never runs after saving": {
			"    - save: true\n      findings:\n        - '2:3-9 price: caviar has no price'\n", "",
			"src/driver/lsp/lsp.yaml:21:7", "event lintOnSave of the document menu",
		},
		"a slow check whose only finding comes from the schema": {
			"    - save: true\n      findings:\n        - '2:3-9 price: caviar has no price'\n",
			"    - save: true\n      findings:\n        - '2:3-9 unknown-key: caviar is no key'\n",
			"src/driver/lsp/lsp.yaml:21:7", "event lintOnSave of the document menu",
		},
	} {
		root := menuWith(t, test.without, test.instead)

		findings := gapsOf(t, root)
		at := slices.IndexFunc(findings, func(f forgelint.Finding) bool {
			return f.Path == test.place && strings.HasPrefix(f.Message, "no case proves the "+test.what+"\n")
		})

		if len(findings) != 1 || at == -1 {
			t.Errorf("%s: wanted one gap at %s for the %s, got %+v", name, test.place, test.what, findings)

			continue
		}

		_, example, _ := strings.Cut(findings[at].Message, ":\n\n")
		example = strings.NewReplacer(
			"<REPLACE 1:1-2 rule: message>", "1:1-2 price: caviar has no price",
			"<REPLACE file:1:1-2>", "menuDir/menu.yaml:1:1-2",
		).Replace(example)

		programtest.Write(t, root, cases, programtest.Read(t, root, cases)+openPart.ReplaceAllString(example, "a"))

		if left := gapsOf(t, root); len(left) != 0 {
			t.Errorf("%s: the example closes no gap: %+v\n%s", name, left, example)
		}
	}
}

func TestAServerWithoutCasesHasOneGapForEachEventAndEachAction(t *testing.T) {
	root := menuWith(t, "", "")
	programtest.Write(t, root, cases, "guests_print:\n  files:\n    menuDir/guests.txt: |\n      Ada\n  run:\n    - guests\n  expect:\n    stdout: |\n      Ada\n")

	places := []string{}
	for _, f := range gapsOf(t, root) {
		if strings.HasPrefix(f.Path, "src/driver/lsp/") {
			places = append(places, f.Path)
		}
	}

	want := []string{"src/driver/lsp/lsp.yaml:21:7", "src/driver/lsp/lsp.yaml:27:7", "src/driver/lsp/lsp.yaml:31:7", "src/driver/lsp/lsp.yaml:32:7", "src/driver/lsp/lsp.yaml:34:7"}
	if !slices.Equal(places, want) {
		t.Fatalf("got  %v\nwant %v", places, want)
	}
}
