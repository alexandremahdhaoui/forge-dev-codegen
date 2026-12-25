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

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
	"sigs.k8s.io/yaml"
)

var yamlExampleRe = regexp.MustCompile("(?s)```yaml\n(.*?)```")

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

		for _, example := range yamlExampleRe.FindAllStringSubmatch(string(content), -1) {
			var parsed any

			err := yaml.UnmarshalStrict([]byte(example[1]), &parsed)
			switch {
			case strings.HasPrefix(example[1], "binary:"):
				_, err = hexrust.ParseWiring([]byte(example[1]))
			case strings.Contains(example[1], "\ncontrollers:\n"):
				_, err = controllers.Parse([]byte(example[1]))
			}

			if err != nil {
				t.Errorf("%s holds an example that does not parse: %v\n%s", guide, err, example[1])
			}
		}
	}
}
