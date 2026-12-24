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
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargocrate"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
)

type cargoMessage struct {
	Reason       string            `json:"reason"`
	PackageID    string            `json:"package_id"`
	ManifestPath string            `json:"manifest_path"`
	Target       cargocrate.Target `json:"target"`
	Message      diagnostic        `json:"message"`
}

type diagnostic struct {
	Type     string         `json:"$message_type"`
	Message  string         `json:"message"`
	Code     diagnosticCode `json:"code"`
	Level    string         `json:"level"`
	Spans    []span         `json:"spans"`
	Children []diagnostic   `json:"children"`
	Rendered string         `json:"rendered"`
}

type diagnosticCode struct {
	Code        string  `json:"code"`
	Explanation *string `json:"explanation"`
}

type span struct {
	File                    string     `json:"file_name"`
	ByteStart               int        `json:"byte_start"`
	ByteEnd                 int        `json:"byte_end"`
	LineStart               int        `json:"line_start"`
	LineEnd                 int        `json:"line_end"`
	ColumnStart             int        `json:"column_start"`
	ColumnEnd               int        `json:"column_end"`
	IsPrimary               bool       `json:"is_primary"`
	Text                    []struct{} `json:"text"`
	Label                   *string    `json:"label"`
	SuggestedReplacement    *string    `json:"suggested_replacement"`
	SuggestionApplicability *string    `json:"suggestion_applicability"`
	Expansion               *struct{}  `json:"expansion"`
}

func layoutMessages(crate cargocrate.Crate) ([]string, error) {
	if !crate.IsPackage() {
		return nil, nil
	}

	options, hasStage, err := goldenpath.StageOf(crate.Directory())
	if err != nil || !hasStage {
		return nil, err
	}

	findings, err := goldenpath.Check(options)
	if err != nil {
		return nil, fmt.Errorf("checking the layout of %q: %w", crate.Directory(), err)
	}

	var lines []string

	for _, finding := range findings {
		files, err := filesOf(crate.Directory(), finding.Path)
		if err != nil {
			return nil, err
		}

		shown := diagnostic{
			Type:     "diagnostic",
			Message:  finding.Message,
			Code:     diagnosticCode{Code: finding.Rule},
			Level:    "error",
			Children: []diagnostic{},
			Rendered: fmt.Sprintf("error[%s]: %s\n --> %s:%d\n", finding.Rule, finding.Message, finding.Path, finding.Line()),
		}

		for _, file := range files {
			place, err := spanOf(file, finding.Line())
			if err != nil {
				return nil, err
			}

			shown.Spans = append(shown.Spans, place)
		}

		line, err := json.Marshal(cargoMessage{
			Reason:       "compiler-message",
			PackageID:    crate.ID,
			ManifestPath: crate.ManifestPath,
			Target:       crate.Library(),
			Message:      shown,
		})
		if err != nil {
			return nil, fmt.Errorf("writing the finding about %s: %w", finding.Path, err)
		}

		lines = append(lines, string(line)+"\n")
	}

	return lines, nil
}

func filesOf(directory, place string) ([]string, error) {
	full := filepath.Join(directory, place)

	info, err := os.Stat(full)
	if err == nil && !info.IsDir() {
		return []string{full}, nil
	}

	if err != nil {
		full = filepath.Dir(full)
	}

	var files []string

	err = filepath.WalkDir(full, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}

		if filepath.Ext(file) == ".rs" {
			files = append(files, file)
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("listing the files of %q: %w", full, err)
	}

	if full == directory || len(files) == 0 {
		return []string{filepath.Join(directory, "Cargo.toml")}, nil
	}

	return files, nil
}

func spanOf(file string, line int) (span, error) {
	content, err := os.ReadFile(file)
	if err != nil {
		return span{}, fmt.Errorf("reading the place of a finding: %w", err)
	}

	end := 1
	if lines := strings.Split(string(content), "\n"); line <= len(lines) {
		end = len([]rune(lines[line-1])) + 1
	}

	return span{File: file, LineStart: line, LineEnd: line, ColumnStart: 1, ColumnEnd: end, IsPrimary: true, Text: []struct{}{}}, nil
}
