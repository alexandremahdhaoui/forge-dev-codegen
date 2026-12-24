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

package controllers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/concretefunctions"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goldenpath"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/portkinds"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

const (
	File      = "controllers.yaml"
	cargoFile = "Cargo.toml"
)

type Spec struct {
	Settings      Parameters
	Types         []Type
	Stores        []Store
	Controllers   []Controller
	KindPorts     []portkinds.Port
	ConcretePorts []concretefunctions.Port
	Errors        []DeclaredError
	Login         *Login
}

type document struct {
	Settings    map[string]json.RawMessage `json:"settings"`
	Types       map[string]json.RawMessage `json:"types"`
	Stores      map[string]json.RawMessage `json:"stores"`
	Controllers map[string]json.RawMessage `json:"controllers"`
	Errors      map[string]json.RawMessage `json:"errors"`
	Login       json.RawMessage            `json:"login"`
}

var camelCase = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)

func Read(rootDir string) (Spec, error) {
	doc, err := os.ReadFile(filepath.Join(rootDir, File))
	if errors.Is(err, fs.ErrNotExist) {
		return Spec{}, fmt.Errorf("%s has no %s, the file stands beside %s", rootDir, File, cargoFile)
	}

	if err != nil {
		return Spec{}, fmt.Errorf("reading %s: %w", File, err)
	}

	return Parse(doc)
}

func ReadForDriver(cellDir string) (Spec, error) {
	root, err := RootOf(cellDir, goldenpath.DriverDirectory)
	if err != nil {
		return Spec{}, err
	}

	return Read(root)
}

func RootOf(cellDir, parent string) (string, error) {
	cell, err := filepath.Abs(cellDir)
	if err != nil {
		return "", fmt.Errorf("finding the root of the cell %q: %w", cellDir, err)
	}

	for root := cell; ; root = filepath.Dir(root) {
		if _, err := os.Stat(filepath.Join(root, cargoFile)); err == nil {
			return root, checkPlace(root, cell, parent)
		}

		if root == filepath.Dir(root) {
			return "", fmt.Errorf("no %s lies in %s or above it", cargoFile, cell)
		}
	}
}

func checkPlace(root, cell, parent string) error {
	relative, err := filepath.Rel(root, cell)
	if err != nil {
		return fmt.Errorf("finding the place of the cell %q: %w", cell, err)
	}

	place := filepath.ToSlash(relative)
	if fault := goldenpath.DirectoryFault(place); fault != "" {
		return errors.New(fault)
	}

	if filepath.ToSlash(filepath.Dir(relative)) != parent {
		return fmt.Errorf("this generator fills a directory of %s and not %s", parent, place)
	}

	return nil
}

func Parse(doc []byte) (Spec, error) {
	s, err := parse(doc)
	if err != nil {
		return Spec{}, fmt.Errorf("reading %s: %w", File, err)
	}

	return s, nil
}

func parse(doc []byte) (Spec, error) {
	raw, err := yaml.YAMLToJSONStrict(doc)
	if err != nil {
		return Spec{}, fmt.Errorf("parsing the document: %w", err)
	}

	if err := configgen.RefuseASecondDocument(doc); err != nil {
		return Spec{}, err
	}

	var d document
	if err := configgen.Decode(raw, &d); err != nil {
		return Spec{}, err
	}

	for _, block := range []struct {
		name    string
		entries map[string]json.RawMessage
	}{{"errors", d.Errors}, {"settings", d.Settings}, {"stores", d.Stores}, {"types", d.Types}} {
		if block.entries != nil && len(block.entries) == 0 {
			return Spec{}, fmt.Errorf("%s is empty, leave the key out", block.name)
		}
	}

	if len(d.Controllers) == 0 {
		return Spec{}, fmt.Errorf("controllers is empty, a program has at least one controller")
	}

	s := Spec{}

	for _, read := range []func(document) error{
		s.readErrors, s.readSettings, s.readTypes, s.readStores, s.readControllers, s.readLogin,
	} {
		if err := read(d); err != nil {
			return Spec{}, err
		}
	}

	return s, s.check()
}

func (s *Spec) check() error {
	for _, check := range []func() error{s.checkHomeOfChanges, s.checkRows, s.checkFormats, s.checkConsumers} {
		if err := check(); err != nil {
			return err
		}
	}

	return nil
}

func (s *Spec) Type(name string) (Type, bool) {
	return find(s.Types, func(t Type) bool { return t.Name == name })
}

func (s *Spec) Store(name string) (Store, bool) {
	return find(s.Stores, func(store Store) bool { return store.Name == name })
}

func (s *Spec) Call(call string) (Controller, Method, error) {
	name, called, dotted := strings.Cut(call, ".")
	if !dotted || name == "" || called == "" {
		return Controller{}, Method{}, fmt.Errorf("%q names no method, write Controller.method", call)
	}

	controller, known := find(s.Controllers, func(c Controller) bool { return c.Name == name })
	if !known {
		return Controller{}, Method{}, fmt.Errorf("%s has no controller %s, the controllers are %s", File, name, namesOf(s.Controllers, func(c Controller) string { return c.Name }))
	}

	method, known := find(controller.Methods, func(m Method) bool { return m.Name == called })
	if !known {
		return Controller{}, Method{}, fmt.Errorf("controller %s has no method %s, the methods are %s", name, called, namesOf(controller.Methods, func(m Method) string { return m.Name }))
	}

	return controller, method, nil
}

func (s *Spec) typeNames() string {
	return namesOf(s.Types, func(t Type) string { return t.Name })
}

func find[T any](entries []T, holds func(T) bool) (T, bool) {
	at := slices.IndexFunc(entries, holds)
	if at == -1 {
		var none T

		return none, false
	}

	return entries[at], true
}

func namesOf[T any](entries []T, name func(T) string) string {
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, name(entry))
	}

	return list(names)
}

func list(names []string) string {
	if len(names) == 0 {
		return "none"
	}

	return strings.Join(names, ", ")
}

func checkCamelCase(name string) error {
	if !camelCase.MatchString(name) {
		return fmt.Errorf("the name is not camel case")
	}

	if !rustname.IsFieldName(name) {
		return fmt.Errorf("the name gives no name of Rust")
	}

	return nil
}

func checkPascalCase(name string) error {
	if !rustname.IsPascalIdent(name) {
		return fmt.Errorf("the name starts with an upper case letter and holds letters and digits")
	}

	return nil
}

func refuseEqualNames(names []string) error {
	first := map[string]string{}

	for _, name := range names {
		snake := rustname.Snake(name)
		if earlier, taken := first[snake]; taken {
			return fmt.Errorf("%q and %q both have the name %s in Rust", earlier, name, snake)
		}

		first[snake] = name
	}

	return nil
}

func keysOf(raw json.RawMessage, known ...string) (map[string]json.RawMessage, error) {
	var held map[string]json.RawMessage
	if err := json.Unmarshal(raw, &held); err != nil || held == nil {
		return nil, fmt.Errorf("it holds %s, it takes a map with the keys %s", raw, strings.Join(known, ", "))
	}

	for _, key := range slices.Sorted(maps.Keys(held)) {
		if !slices.Contains(known, key) {
			return nil, fmt.Errorf("unknown key %q, the keys are %s", key, strings.Join(known, ", "))
		}
	}

	return held, nil
}
