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

package hexrust_test

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/chartgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

var variableOfTheTool = regexp.MustCompile(`\bMEMO_`)

func TestThePrefixChangesTheNameOfEachVariableAndNothingElse(t *testing.T) {
	plain, err := toolWith(t)
	if err != nil {
		t.Fatal(err)
	}

	prefixed, err := toolWith(t, [3]string{wiringFile, "binary: memo\n", "binary: memo\nenvPrefix: GOLDEN\n"})
	if err != nil {
		t.Fatal(err)
	}

	if got, want := slices.Sorted(maps.Keys(prefixed)), slices.Sorted(maps.Keys(plain)); !slices.Equal(got, want) {
		t.Fatalf("the prefix changes the files\nwith:    %q\nwithout: %q", got, want)
	}

	for path, content := range plain {
		if want := variableOfTheTool.ReplaceAllString(content, "GOLDEN_"); prefixed[path] != want {
			t.Errorf("%s changes more or less than the names of its variables:\n%s", path, prefixed[path])
		}
	}

	for _, file := range []string{hexrust.ConfigSpecFile, mainOfTheTool} {
		if !strings.Contains(prefixed[file], "GOLDEN_HEALTH_ADDR") {
			t.Errorf("%s names no variable GOLDEN_HEALTH_ADDR", file)
		}
	}

	compareTheKeys(t, keysOf(t, plain), keysOf(t, prefixed))
	compareTheCharts(t, chartOf(t, plain), chartOf(t, prefixed))
}

func chartOf(t *testing.T, files map[string]string) []chartgen.File {
	t.Helper()

	chart, err := chartgen.Generate(chartgen.Options{Name: "memo", OpenapiSpec: []byte(files[hexrust.ConfigSpecFile])})
	if err != nil {
		t.Fatal(err)
	}

	return chart
}

func compareTheCharts(t *testing.T, plain, prefixed []chartgen.File) {
	t.Helper()

	if len(plain) == 0 || len(plain) != len(prefixed) {
		t.Fatalf("the chart has %d files without the prefix and %d with it", len(plain), len(prefixed))
	}

	for i, file := range plain {
		if want := variableOfTheTool.ReplaceAllString(file.Content, "GOLDEN_"); prefixed[i].Content != want {
			t.Errorf("%s of the chart changes more or less than the names of the variables:\n%s", file.Path, prefixed[i].Content)
		}
	}
}

func keysOf(t *testing.T, files map[string]string) []configgen.Key {
	t.Helper()

	program, err := configgen.FromOpenAPI([]byte(files[hexrust.ConfigSpecFile]), "memo")
	if err != nil {
		t.Fatal(err)
	}

	return program.Config
}

func compareTheKeys(t *testing.T, plain, prefixed []configgen.Key) {
	t.Helper()

	if len(plain) < 10 || len(plain) != len(prefixed) {
		t.Fatalf("the program has %d settings without the prefix and %d with it", len(plain), len(prefixed))
	}

	for i, key := range plain {
		want := strings.Replace(key.Env, "MEMO_", "GOLDEN_", 1)
		if got := prefixed[i]; got.Env != want || got.Flag != key.Flag || got.Name != key.Name || got.Default != key.Default {
			t.Errorf("the setting %s has the variable %s, the flag --%s and the default %q, want %s, --%s and %q",
				got.Name, got.Env, got.Flag, got.Default, want, key.Flag, key.Default)
		}
	}
}

func TestAVariableWithItsOwnNameIsComparedWithThePrefixOfTheWiring(t *testing.T) {
	withTheVariable := func(t *testing.T, variable string) error {
		t.Helper()

		root := copyOfTheProgram(t)
		programtest.Set(t, root, wiringFile, "envPrefix", "GOLDEN")
		programtest.Set(t, root, specFile, "settings noteEnd x-env", variable)

		_, err := generate(t, root, cellsOfTheProgram...)

		return err
	}

	if err := withTheVariable(t, "SOCIAL_NOTE_DIR"); err != nil {
		t.Errorf("a name that no other setting has is refused: %v", err)
	}

	const want = "the environment variable GOLDEN_NOTE_DIR already belongs to key"

	if err := withTheVariable(t, "GOLDEN_NOTE_DIR"); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("the error is %v, want %s", err, want)
	}
}
