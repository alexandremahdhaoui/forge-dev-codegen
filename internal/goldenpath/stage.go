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

package goldenpath

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
)

const engineName = "goldenpath-lint"

func StageOf(rootDir string) (Options, bool, error) {
	content, err := os.ReadFile(filepath.Join(rootDir, "forge.yaml"))
	if os.IsNotExist(err) {
		return Options{}, false, nil
	}
	if err != nil {
		return Options{}, false, fmt.Errorf("reading forge.yaml of %q: %w", rootDir, err)
	}

	var forge struct {
		Test []struct {
			Runner string `json:"runner"`
			Spec   struct {
				Layout             string   `json:"layout"`
				CratesOfEveryLayer []string `json:"cratesOfEveryLayer"`
			} `json:"spec"`
		} `json:"test"`
	}
	if err := yaml12.Decode(content, &forge); err != nil {
		return Options{}, false, fmt.Errorf("parsing forge.yaml of %q: %w", rootDir, err)
	}

	for _, stage := range forge.Test {
		if path.Base(stage.Runner) == engineName {
			return Options{Layout: stage.Spec.Layout, RootDir: rootDir, CratesOfEveryLayer: stage.Spec.CratesOfEveryLayer}, true, nil
		}
	}

	return Options{}, false, nil
}

var lineRe = regexp.MustCompile(`^line (\d+) `)

func (f Finding) Line() int {
	if found := lineRe.FindStringSubmatch(f.Message); found != nil {
		if line, err := strconv.Atoi(found[1]); err == nil {
			return line
		}
	}

	return 1
}
