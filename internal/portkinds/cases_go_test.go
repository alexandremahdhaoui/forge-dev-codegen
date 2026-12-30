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

package portkinds

import (
	"fmt"
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goname"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const (
	jsonValuesOfTheSamples = "example.org/kinds/jsonvalues"
	logsOfTheSamples       = "example.org/kinds/logs"
	plainLogs              = `package logs

import (
	"context"
	"fmt"
	"os"
)

func Warnf(_ context.Context, format string, values ...any) {
	_, _ = fmt.Fprintf(os.Stderr, format+"\n", values...)
}
`
)

const casesInGo = `package %[1]s_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"example.org/kinds/%[1]s"
	"example.org/kinds/%[1]s/types"
)

var _ types.Unused

func created(t *testing.T, earlier []string, text, pattern string) []string {
	t.Helper()

	if !regexp.MustCompile("^"+strings.ReplaceAll(pattern, "#", "[0-9a-f]")+"$").MatchString(text) || slices.Contains(earlier, text) {
		t.Errorf("%%q does not fit %%q or came before", text, pattern)
	}

	return append(earlier, text)
}
`

func (s sample) directory() string { return goname.Word(s.port.Kind) }

func (s sample) goFiles() (map[string]string, error) {
	place := "example.org/kinds/" + s.directory()

	files, err := s.port.GoFiles(GoPlace{Header: sampleHeader, Package: s.directory(), Types: place + "/types", JSONValues: jsonValuesOfTheSamples, Logs: logsOfTheSamples})
	if err != nil {
		return nil, err
	}

	written := map[string]string{}
	types := "package types\n\ntype Unused struct{}\n"

	for _, setting := range sortedKeys(s.port.schemas) {
		types += "\ntype " + s.port.schemas[setting].Name + " struct {\n"
		for _, property := range s.port.schemas[setting].Properties {
			types += goname.Exported(property.Name) + " " + map[string]string{"string": "string", "integer": "int64"}[property.Type] + "\n"
		}

		types += "}\n"
	}

	for _, file := range append(files, File{Origin: "types/types.go", Content: types}) {
		formatted, err := format.Source([]byte(file.Content))
		if err != nil {
			return nil, fmt.Errorf("formatting %s: %w\n%s", file.Origin, err, file.Content)
		}

		written[file.Origin] = string(formatted)
	}

	return written, nil
}

func (s sample) goValue(typeName string, value any) string {
	schema, held := s.port.schemas[typeName]
	if setting, given := s.port.settings[typeName]; given {
		return goLiteral(value, setting.Go)
	}

	if !held {
		return goLiteral(value, typeName)
	}

	fields := []string{}
	for _, property := range schema.Properties {
		fields = append(fields, goname.Exported(property.Name)+": "+goLiteral(value, property.Type))
	}

	return "types." + schema.Name + "{" + strings.Join(fields, ", ") + "}"
}

func goLiteral(value any, kind string) string {
	switch kind {
	case cellmanifest.FieldTypeString:
		return strconv.Quote(fmt.Sprint(value))
	case cellmanifest.FieldTypeDuration:
		return fmt.Sprint(nanosecondsOf(value))
	default:
		return fmt.Sprint(value)
	}
}

func (s sample) goConfig(c Case) string {
	given := []string{}

	for _, key := range sortedKeys(c.Config) {
		if held, isASetting := s.port.settings[key]; isASetting {
			given = append(given, goname.Exported(key)+": "+goLiteral(c.Config[key], held.Go))
			continue
		}

		_, setting := s.kind.placeholders(c.Adapter, key)
		if setting == "" {
			given = append(given, goname.Exported(key)+": "+goLiteral(c.Config[key], s.kind.Adapters[c.Adapter].Config[key].Type))
		}

		for _, property := range s.port.schemas[setting].Properties {
			given = append(given, goname.Exported(property.Field)+": "+goLiteral(c.Config[key], property.Type))
		}
	}

	return strings.Join(given, ", ")
}

func (s sample) goCases() string {
	out := fmt.Sprintf(casesInGo, s.directory())

	for i, c := range s.kind.cases {
		adapter := s.directory() + "." + "New" + goname.Exported(c.Adapter) + "(t.Context(), " + s.directory() + "." + goname.Exported(c.Adapter) + "Config{" + s.goConfig(c) + "})"
		out += fmt.Sprintf("\nfunc TestCase%d(t *testing.T) {\n\tt.Log(%q)\n\n\tport, err := %s\n\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n", i, c.Name, adapter)

		if slices.ContainsFunc(c.Calls, func(call Call) bool { return call.Random != "" }) {
			out += "\n\tvar earlier []string\n"
		}

		for _, call := range c.Calls {
			method := s.kind.Methods[slices.IndexFunc(s.kind.Methods, func(m Method) bool { return m.Name == call.Method })]
			words := []string{"t.Context()"}

			for _, argument := range method.Takes {
				words = append(words, s.goValue(argument.Type, call.Takes[argument.Name]))
			}

			called := "port." + goname.Exported(method.Name) + "(" + strings.Join(words, ", ") + ")"

			switch {
			case call.Random != "":
				out += "\n\tearlier = created(t, earlier, " + called + ", " + strconv.Quote(call.Random) + ")\n"
			case call.Refuses != "":
				out += "\n\tif _, err := " + called + "; err == nil || !strings.Contains(err.Error(), " + strconv.Quote(call.Refuses) + ") {\n\t\tt.Errorf(\"got %v\", err)\n\t}\n"
			case s.kind.Fails:
				out += "\n\tif got, err := " + called + "; err != nil || got != (" + s.goValue(method.Answers, call.Answers) + ") {\n\t\tt.Errorf(\"got %+v and %v\", got, err)\n\t}\n"
			default:
				out += "\n\tif got := " + called + "; got != " + s.goValue(method.Answers, call.Answers) + " {\n\t\tt.Errorf(\"got %v\", got)\n\t}\n"
			}
		}

		out += "}\n"
	}

	return out
}

func TestEveryCaseOfEveryKindOfAServerHoldsAgainstTheGeneratedGoAdapter(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.org/kinds\n\ngo 1.26.5\n")

	jsonValues, err := os.ReadFile("../hexgo/templates/json_values.go.tmpl")
	if err != nil {
		t.Fatal(err)
	}

	writeFile(t, filepath.Join(root, "jsonvalues", "jsonvalues.go"), strings.ReplaceAll(string(jsonValues), "{{ .Header }}", sampleHeader))

	writeFile(t, filepath.Join(root, "logs", "logs.go"), plainLogs)

	count := 0
	table := embeddedTable(t).ofServers().WrittenIn(Go)

	for _, name := range table.Names() {
		s, err := sampleIn(Go, table, name)
		if err != nil {
			t.Fatalf("resolving a sample of %s: %v", name, err)
		}

		files, err := s.goFiles()
		if err != nil {
			t.Fatalf("rendering a sample of %s: %v", name, err)
		}

		files["cases_test.go"] = s.goCases()
		for file, content := range files {
			writeFile(t, filepath.Join(root, s.directory(), file), content)
		}

		count += len(s.kind.cases)
	}

	for _, arguments := range [][]string{{"vet", "./..."}, {"test", "-race", "-v", "./..."}} {
		command := exec.Command("go", arguments...)
		command.Dir = root
		command.Env = append(os.Environ(), "GOWORK=off")

		out, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("go %s: %v\n%s", arguments[0], err, out)
		}

		if passed := strings.Count(string(out), "--- PASS: TestCase"); arguments[0] == "test" && (passed != count || count == 0) {
			t.Errorf("%d of %d cases ran\n%s", passed, count, out)
		}
	}
}

func outcomeInGo(table Table, name string) ([]any, error) {
	if !slices.Contains(table.WrittenIn(Go).Names(), name) {
		return nil, nil
	}

	s, err := sampleIn(Go, table, name)
	if err != nil {
		return nil, err
	}

	rendered, err := s.goFiles()

	return []any{rendered, s.port.GoAdapters(), s.goCases(), table.Owners(Go)}, err
}
