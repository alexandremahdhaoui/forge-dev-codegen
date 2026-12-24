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

package layercheck

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargocrate"
)

const stageOfTheLayout = "test:\n  - name: goldenpath\n    runner: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/goldenpath-lint\n    spec:\n      layout: rust\n"

type shown struct {
	Reason   string            `json:"reason"`
	Package  string            `json:"package_id"`
	Manifest string            `json:"manifest_path"`
	Target   cargocrate.Target `json:"target"`
	Message  struct {
		Level    string `json:"level"`
		Message  string `json:"message"`
		Rendered string `json:"rendered"`
		Code     struct {
			Code string `json:"code"`
		} `json:"code"`
		Spans []struct {
			File      string `json:"file_name"`
			Line      int    `json:"line_start"`
			EndColumn int    `json:"column_end"`
			IsPrimary bool   `json:"is_primary"`
		} `json:"spans"`
	} `json:"message"`
}

func messageWith(t *testing.T, messages []string, rule string) shown {
	t.Helper()

	for _, line := range messages {
		var read shown
		if err := json.Unmarshal([]byte(line), &read); err != nil {
			t.Fatalf("the message is no JSON: %v: %s", err, line)
		}

		if read.Message.Code.Code == rule {
			return read
		}
	}

	t.Fatalf("no message has the code %s: %q", rule, messages)

	return shown{}
}

func TestTheEditorShowsAWrongPlaceOnEachFileOfTheWrongDirectory(t *testing.T) {
	root := crateWithDirectories(t, map[string]string{
		"forge.yaml":                          stageOfTheLayout,
		"src/cli/mod.rs":                      "",
		"src/cli/controller/greet.rs":         "",
		"src/driver/tray/mod.rs":              "pub fn click() {}\n\npub fn planted() {\n    super::pad::click()\n}\n",
		"src/controller/greeting/greeting.rs": "",
	})

	messages := messagesOf(t, filepath.Join(root, "src", "lib.rs"))

	wrongPlace := messageWith(t, messages, "rust-src-layout")
	if wrongPlace.Reason != "compiler-message" || wrongPlace.Package == "" || wrongPlace.Target.Source == "" || wrongPlace.Manifest != filepath.Join(root, "Cargo.toml") {
		t.Errorf("the message has not the form of cargo: %+v", wrongPlace)
	}

	const want = "src/cli is not a directory of the layout, move its files to src/driver/cli"
	if wrongPlace.Message.Level != "error" || wrongPlace.Message.Message != want {
		t.Errorf("got %+v", wrongPlace.Message)
	}

	var files []string
	for _, span := range wrongPlace.Message.Spans {
		files = append(files, span.File)

		if !span.IsPrimary || span.Line != 1 {
			t.Errorf("the place in %s is wrong: %+v", span.File, span)
		}
	}

	if !slices.Equal(files, []string{filepath.Join(root, "src/cli/controller/greet.rs"), filepath.Join(root, "src/cli/mod.rs")}) {
		t.Errorf("the message stands on the files %q", files)
	}

	otherDriver := messageWith(t, messages, "rust-driver-uses-driver")
	if span := otherDriver.Message.Spans[0]; span.File != filepath.Join(root, "src/driver/tray/mod.rs") || span.Line != 4 || span.EndColumn < 10 {
		t.Errorf("the message does not stand on line 4 of the driver: %+v", span)
	}

	if missing := messageWith(t, messages, "rust-clippy-link"); len(missing.Message.Spans) != 1 {
		t.Errorf("the message about the link has no place: %+v", missing)
	}
}

func TestTheEditorChecksTheLayoutOnlyForACrateWithTheStage(t *testing.T) {
	root := crateWithDirectories(t, map[string]string{"src/cli/mod.rs": "", "forge.yaml": "name: hello\n"})

	if messages := messagesOf(t, filepath.Join(root, "src", "lib.rs")); messages[0] != "" {
		t.Fatalf("the editor shows a message without the stage: %q", messages)
	}
}
