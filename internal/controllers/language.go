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

package controllers

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/gomodule"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
)

type Language string

const (
	Rust Language = portkinds.Rust
	Go   Language = portkinds.Go
)

var fileAtTheRoot = map[Language]string{Rust: cargoFile, Go: gomodule.File}

func (l Language) Read(rootDir string) (Spec, error) { return l.ReadBeside(rootDir, nil) }

func (l Language) ReadBeside(rootDir string, documentOfTheCell []byte) (Spec, error) {
	doc, err := os.ReadFile(filepath.Join(rootDir, File))
	if errors.Is(err, fs.ErrNotExist) {
		return Spec{}, fmt.Errorf("%s has no %s, the file stands beside %s", rootDir, File, fileAtTheRoot[l])
	}

	if err != nil {
		return Spec{}, fmt.Errorf("reading %s: %w", File, err)
	}

	return l.read(doc, documents{rootDir: rootDir, ofTheCell: documentOfTheCell})
}

func (l Language) Parse(doc []byte) (Spec, error) { return l.read(doc, documents{}) }

func (l Language) read(doc []byte, d documents) (Spec, error) {
	s, err := l.parse(doc)
	if err == nil {
		err = errors.Join(s.readDocumentTypes(d), s.checkStatuses(d.rootDir))
	}

	if err != nil {
		return Spec{}, refusal.In(refusal.Controllers, fmt.Errorf("reading %s: %w", File, err))
	}

	return s, nil
}

func (s Shape) Go(types string) string {
	switch s.Kind {
	case Integer:
		return "int64"
	case Number:
		return "float64"
	case Boolean:
		return "bool"
	case Bytes:
		return "[]byte"
	case Named:
		return types + s.Type
	case List:
		return "[]" + s.Item.Go(types)
	case Map:
		return "map[string]" + s.Item.Go(types)
	case Optional:
		return "*" + s.Item.Go(types)
	default:
		return "string"
	}
}

func (e DeclaredError) GoFormat() (string, []string) {
	shown := []string{}
	for _, found := range errorValue.FindAllStringSubmatch(e.Message, -1) {
		shown = append(shown, found[1])
	}

	return errorValue.ReplaceAllLiteralString(strings.ReplaceAll(e.Message, "%", "%%"), "%s"), shown
}
