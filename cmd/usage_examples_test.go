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
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/program"
	"sigs.k8s.io/yaml"
)

var (
	yamlExampleRe = regexp.MustCompile("(?s)```yaml\n(.*?)```")
	schemaRe      = regexp.MustCompile(`(?m)^ +schema: (\w+)$`)
)

type guideReader struct{ config, beforeTheControllers string }

func (g *guideReader) read(t *testing.T, example string) error {
	t.Helper()

	switch {
	case strings.HasPrefix(example, "binary:"):
		_, err := program.ParseWiring([]byte(example))

		return err
	case strings.HasPrefix(example, "openapi:\n"):
		g.config = example
	case strings.HasPrefix(example, "controllers:\n") && g.beforeTheControllers == "":
		return errors.New("no complete example with types stands before this block")
	case strings.HasPrefix(example, "controllers:\n"):
		return g.readControllers(t, g.beforeTheControllers+example)
	case strings.Contains(example, "\ncontrollers:\n"):
		before, _, _ := strings.Cut(example, "\ncontrollers:\n")
		g.beforeTheControllers = before + "\n"

		return g.readControllers(t, example)
	}

	var parsed any

	return yaml.UnmarshalStrict([]byte(example), &parsed)
}

func (g *guideReader) readControllers(t *testing.T, declared string) error {
	t.Helper()

	if g.config == "" {
		_, err := controllers.Parse([]byte(declared))

		return err
	}

	var config struct {
		OpenAPI struct {
			SpecPath string `json:"specPath"`
		} `json:"openapi"`
	}

	if err := yaml.UnmarshalStrict([]byte(g.config), &config); err != nil {
		return err
	}

	root := t.TempDir()

	for name, content := range map[string]string{
		"controllers.yaml":      declared,
		"forge-dev.yaml":        g.config,
		config.OpenAPI.SpecPath: documentWithTheSchemasOf(declared),
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	_, err := controllers.Read(root)

	return err
}

func documentWithTheSchemasOf(declared string) string {
	document := "openapi: 3.0.3\ninfo:\n  title: guide\n  version: v1\npaths: {}\ncomponents:\n  schemas:\n"

	for _, schema := range schemaRe.FindAllStringSubmatch(declared, -1) {
		document += "    " + schema[1] + ":\n      type: object\n      properties:\n        name:\n          type: string\n"
	}

	return document
}

func TestEveryYamlExampleOfAUsageGuideParses(t *testing.T) {
	guides, err := filepath.Glob("*/docs/usage.md")
	if err != nil || len(guides) == 0 {
		t.Fatalf("no usage guide found: %v", err)
	}

	for _, guide := range guides {
		content, err := os.ReadFile(guide)
		if err != nil {
			t.Fatal(err)
		}

		var reader guideReader

		for _, at := range yamlExampleRe.FindAllSubmatchIndex(content, -1) {
			example := string(content[at[2]:at[3]])

			if err := reader.read(t, example); err != nil {
				t.Errorf("%s:%d holds an example that does not parse: %v\n%s", guide, bytes.Count(content[:at[2]], []byte("\n"))+1, err, example)
			}
		}
	}
}
