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

package kindkeys

import (
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
)

const Refused = "refused: "

func FilesOf(t testing.TB, kinds fs.FS, name string) fstest.MapFS {
	t.Helper()

	files := fstest.MapFS{}

	err := fs.WalkDir(kinds, name, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}

		content, err := fs.ReadFile(kinds, file)
		files[file] = &fstest.MapFile{Data: content}

		return err
	})
	if err != nil {
		t.Fatalf("copying the kind %s: %v", name, err)
	}

	return files
}

func placesIn(value interface{}, at []interface{}) [][]interface{} {
	places := [][]interface{}{}

	visit := func(step, inner interface{}) {
		place := append(append([]interface{}{}, at...), step)
		places = append(places, place)
		places = append(places, placesIn(inner, place)...)
	}

	switch typed := value.(type) {
	case map[string]interface{}:
		for _, key := range slices.Sorted(maps.Keys(typed)) {
			visit(key, typed[key])
		}
	case []interface{}:
		for i, item := range typed {
			visit(i, item)
		}
	}

	return places
}

func without(value interface{}, place []interface{}) interface{} {
	switch typed := value.(type) {
	case map[string]interface{}:
		kept := map[string]interface{}{}

		for key, inner := range typed {
			switch {
			case key != place[0]:
				kept[key] = inner
			case len(place) > 1:
				kept[key] = without(inner, place[1:])
			}
		}

		return kept
	case []interface{}:
		kept := []interface{}{}

		for i, inner := range typed {
			switch {
			case i != place[0]:
				kept = append(kept, inner)
			case len(place) > 1:
				kept = append(kept, without(inner, place[1:]))
			}
		}

		return kept
	}

	return value
}

func CheckThatEachKeyMatters(t *testing.T, kinds fs.FS, names []string, outcomeOf func(t *testing.T, files fs.FS, name string) string) {
	t.Helper()

	if len(names) == 0 {
		t.Fatalf("the table holds no kind to check")
	}

	for _, name := range names {
		for file, held := range FilesOf(t, kinds, name) {
			if path.Ext(file) != ".yaml" {
				continue
			}

			t.Run(file, func(t *testing.T) {
				t.Parallel()

				checkThatEachKeyOfAFileMatters(t, kinds, name, file, held.Data, outcomeOf)
			})
		}
	}
}

func checkThatEachKeyOfAFileMatters(t *testing.T, kinds fs.FS, name, file string, data []byte, outcomeOf func(t *testing.T, files fs.FS, name string) string) {
	t.Helper()

	var document interface{}
	if err := yaml12.Decode(data, &document); err != nil {
		t.Fatalf("reading %s: %v", file, err)
	}

	outcomeWith := func(held interface{}) string {
		content, err := yaml.Marshal(held)
		if err != nil {
			t.Fatalf("writing %s: %v", file, err)
		}

		changed := FilesOf(t, kinds, name)
		changed[file] = &fstest.MapFile{Data: content}

		return outcomeOf(t, changed, name)
	}

	untouched := outcomeWith(document)
	if strings.HasPrefix(untouched, Refused) {
		t.Fatalf("the kind %s is %s before any key is removed", name, untouched)
	}

	places := placesIn(document, nil)
	if len(places) == 0 {
		t.Fatalf("%s holds no key to remove", file)
	}

	for _, place := range places {
		if outcomeWith(without(document, place)) == untouched {
			t.Errorf("%s without %v generates the same code, so nothing reads that key", file, place)
		}
	}
}
