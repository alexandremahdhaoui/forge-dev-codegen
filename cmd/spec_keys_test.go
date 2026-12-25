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

package cmd_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	specStructRe = regexp.MustCompile(`\ntype Spec struct \{\n((?:\t[^\n]*\n)*)\}`)
	specFieldRe  = regexp.MustCompile("(?m)^\t(\\w+) .*`json:")
)

func TestEveryKeyOfTheSpecOfAnEngineReachesItsCode(t *testing.T) {
	specs, err := filepath.Glob("*/zz_generated.spec.go")
	if err != nil || len(specs) == 0 {
		t.Fatalf("no engine found: %v", err)
	}

	for _, spec := range specs {
		content, err := os.ReadFile(spec)
		if err != nil {
			t.Fatal(err)
		}

		declared := specStructRe.FindSubmatch(content)
		if declared == nil {
			continue
		}

		code := handWrittenCode(t, filepath.Dir(spec))

		for _, field := range specFieldRe.FindAllSubmatch(declared[1], -1) {
			name := string(field[1])
			if !strings.Contains(code, "."+name) {
				t.Errorf("%s accepts the key %s and no code of the engine reads it", filepath.Dir(spec), name)
			}
		}
	}
}

func handWrittenCode(t *testing.T, dir string) string {
	t.Helper()

	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}

	code := ""

	for _, file := range files {
		if strings.HasPrefix(filepath.Base(file), "zz_generated") || strings.HasSuffix(file, "_test.go") {
			continue
		}

		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}

		code += string(content)
	}

	return code
}
