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
	"strings"
	"testing"
)

const oneKey = `
components:
  schemas:
    Spec:
      type: object
      properties:
        addr:
          type: string
          default: "127.0.0.1:0"
`

func TestACellThatNamesNoLanguageGetsOneGoLoaderInItsPackage(t *testing.T) {
	out, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Kind: "cli", Name: "demo", OpenapiSpec: oneKey,
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	if len(out.Files) != 1 || out.Files[0].Path != "zz_generated.config.go" ||
		!strings.Contains(out.Files[0].Content, "\npackage main\n") {
		t.Fatalf("got %+v", out.Files)
	}
}

func TestARefusedSpecNamesTheBinaryAndTheDirectoryOfTheSpec(t *testing.T) {
	_, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Kind: "cli", Name: "demo", SrcDir: "/repo/cmd/demo", OpenapiSpec: strings.Replace(oneKey, "default:", "defualt:", 1),
	})

	if err == nil || !strings.HasPrefix(err.Error(),
		`deriving config keys for "demo" from the spec in "/repo/cmd/demo": mapping key "addr": unknown key "defualt"`) {
		t.Fatalf("got %v", err)
	}
}

func TestARefusedLanguageNamesTheBinary(t *testing.T) {
	_, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Kind: "cli", Language: "cobol", Name: "demo", OpenapiSpec: oneKey,
	})

	if err == nil || !strings.HasPrefix(err.Error(), `emitting config for "demo": no emitter for language "cobol"`) {
		t.Fatalf("got %v", err)
	}
}
