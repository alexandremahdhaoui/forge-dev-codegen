package portkinds

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"testing"
	"testing/fstest"

	"sigs.k8s.io/yaml"
)

func filesOfKind(t *testing.T, name string) fstest.MapFS {
	t.Helper()

	files := fstest.MapFS{}

	err := fs.WalkDir(embedded, name, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}

		content, err := fs.ReadFile(embedded, file)
		files[file] = &fstest.MapFile{Data: content}

		return err
	})
	if err != nil {
		t.Fatalf("copying the kind %s: %v", name, err)
	}

	return files
}

func outcomeOf(t *testing.T, files fs.FS, name string) string {
	t.Helper()

	table, err := Load(files)
	if err != nil {
		return "refused: " + err.Error()
	}

	if len(table.Functions().Names()) > 0 {
		return outcomeOfFunction(t, table, name)
	}

	s, err := sampleOf(table, name)
	if err != nil {
		return "refused: " + err.Error()
	}

	rendered, err := s.rustFiles()
	if err != nil {
		return "refused: " + err.Error()
	}

	port, adapters := s.port.Provides("sample::")
	seeded, takesASeed := table.SeededMethodOf(name)
	directory := t.TempDir()
	writeFile(t, directory+"/Cargo.toml", "[dependencies]\n")

	missing := ""

	for _, adapter := range s.port.adapters {
		alone := s.port
		alone.adapters = []portAdapter{adapter}
		missing += strings.ReplaceAll(fmt.Sprintln(CheckCrates(directory, []Port{alone})), directory, "")
	}

	outcome, err := json.Marshal([]interface{}{rendered, port, adapters, seeded, takesASeed, missing, s.rustCases(), table.Owners(Rust)})
	if err != nil {
		t.Fatalf("writing the outcome of %s: %v", name, err)
	}

	return string(outcome)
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
		for _, key := range sortedKeys(typed) {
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

func TestRemovingAnyKeyOfAnyKindFileChangesTheGeneratedCodeOrIsRefused(t *testing.T) {
	table, err := Embedded()
	if err != nil {
		t.Fatalf("reading the embedded table: %v", err)
	}

	for _, name := range table.Names() {
		files := filesOfKind(t, name)

		for file := range files {
			if path.Ext(file) != ".yaml" {
				continue
			}

			var document interface{}
			if err := yaml.Unmarshal(files[file].Data, &document); err != nil {
				t.Fatalf("reading %s: %v", file, err)
			}

			outcomeWith := func(held interface{}) string {
				content, err := yaml.Marshal(held)
				if err != nil {
					t.Fatalf("writing %s: %v", file, err)
				}

				changed := filesOfKind(t, name)
				changed[file] = &fstest.MapFile{Data: content}

				return outcomeOf(t, changed, name)
			}

			untouched := outcomeWith(document)
			if strings.HasPrefix(untouched, "refused: ") {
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
	}
}
