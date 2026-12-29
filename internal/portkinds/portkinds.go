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

package portkinds

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

//go:embed */kind.yaml */cases.yaml */*/language.yaml */*/body.*
var embedded embed.FS

var Embedded = sync.OnceValues(func() (Table, error) { return Load(embedded) })

type Table struct {
	kinds map[string]Kind
}

type Kind struct {
	Kind     string             `json:"kind"`
	Fails    bool               `json:"fails"`
	Settings map[string]Setting `json:"spec"`
	Methods  []Method           `json:"methods"`
	Adapters map[string]Adapter `json:"adapters"`

	Undo     string     `json:"undo"`
	Function string     `json:"function"`
	Takes    []Argument `json:"takes"`
	Answers  string     `json:"answers"`
	Shows    []string   `json:"shows"`

	cases         []Case
	functionCases []FunctionCase
	languages     map[string]language
}

type Setting struct {
	OneProperty   string `json:"oneProperty"`
	EveryProperty string `json:"everyProperty"`
	Type          string `json:"type"`
}

type Method struct {
	Name    string     `json:"name"`
	Takes   []Argument `json:"takes"`
	Answers string     `json:"answers"`
}

type Argument struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type Adapter struct {
	Settings map[string]string                   `json:"spec"`
	Needs    map[string][]string                 `json:"needs"`
	Config   map[string]cellmanifest.ConfigField `json:"config"`
}

type Case struct {
	Name    string                 `json:"name"`
	Adapter string                 `json:"adapter"`
	Config  map[string]interface{} `json:"config"`
	Calls   []Call                 `json:"calls"`
}

type Call struct {
	Method  string                 `json:"method"`
	Takes   map[string]interface{} `json:"takes"`
	Answers interface{}            `json:"answers"`
	Random  string                 `json:"random"`
	Refuses string                 `json:"refuses"`
}

type language struct {
	Crates  map[string][]string `json:"crates"`
	Helpers []string            `json:"helpers"`
	States  []string            `json:"states"`
	Owns    []string            `json:"owns"`

	body *template.Template
}

const (
	kindFile     = "kind.yaml"
	casesFile    = "cases.yaml"
	languageFile = "language.yaml"
)

const (
	settingString     = "string"
	settingStringList = "stringList"
)

var errEmptySpec = errors.New("its spec holds no setting, leave spec out when there is no setting")

func propertyTypes() []string { return []string{"integer", "string"} }

func adapterSettingTypes() []string { return []string{settingString, settingStringList} }

func Load(files fs.FS) (Table, error) {
	paths, err := fs.Glob(files, "*/"+kindFile)
	if err != nil {
		return Table{}, fmt.Errorf("listing the port kinds: %w", err)
	}

	table := Table{kinds: map[string]Kind{}}

	for _, p := range paths {
		directory := path.Dir(p)

		kind, err := loadKind(files, directory)
		if err != nil {
			return Table{}, fmt.Errorf("reading the port kind %s: %w", directory, err)
		}

		table.kinds[directory] = kind
	}

	return table, nil
}

func loadKind(files fs.FS, directory string) (Kind, error) {
	var kind Kind
	if err := decode(files, path.Join(directory, kindFile), &kind); err != nil {
		return Kind{}, err
	}

	if kind.Kind != directory {
		return Kind{}, fmt.Errorf("%s names the kind %q, a kind carries the name of its directory %q", kindFile, kind.Kind, directory)
	}

	if err := kind.check(); err != nil {
		return Kind{}, fmt.Errorf("%s: %w", kindFile, err)
	}

	if err := kind.loadCases(files, path.Join(directory, casesFile)); err != nil {
		return Kind{}, err
	}

	paths, err := fs.Glob(files, path.Join(directory, "*", languageFile))
	if err != nil {
		return Kind{}, fmt.Errorf("listing the languages: %w", err)
	}

	kind.languages = map[string]language{}

	for _, p := range paths {
		name := path.Base(path.Dir(p))

		loaded, err := kind.loadLanguage(files, path.Dir(p), name)
		if err != nil {
			return Kind{}, fmt.Errorf("the language %s: %w", name, err)
		}

		kind.languages[name] = loaded
	}

	return kind, nil
}

func (k *Kind) loadCases(files fs.FS, file string) error {
	var cases interface{} = &k.cases
	if k.IsFunction() {
		cases = &k.functionCases
	}

	if err := decode(files, file, cases); err != nil {
		return err
	}

	check := Kind.checkCases
	if k.IsFunction() {
		check = Kind.checkFunctionCases
	}

	if err := check(*k); err != nil {
		return fmt.Errorf("%s: %w", casesFile, err)
	}

	return nil
}

func (k Kind) loadLanguage(files fs.FS, directory, name string) (language, error) {
	bodyFile, written := bodyFiles[name]
	if !written {
		return language{}, fmt.Errorf("no generator writes it, the languages are %s", list(sortedKeys(bodyFiles)))
	}

	var loaded language
	if err := decode(files, path.Join(directory, languageFile), &loaded); err != nil {
		return language{}, err
	}

	if err := sameNames(languageFile+" crates", sortedKeys(loaded.Crates), k.bodies()); err != nil {
		return language{}, err
	}

	if err := loaded.checkFunctionKeys(k, name); err != nil {
		return language{}, err
	}

	if err := CheckOwns(name, loaded.Owns); err != nil {
		return language{}, fmt.Errorf("%s %w", languageFile, err)
	}

	source, err := fs.ReadFile(files, path.Join(directory, bodyFile))
	if err != nil {
		return language{}, fmt.Errorf("reading %s: %w", bodyFile, err)
	}

	body, err := template.New(bodyFile).Option("missingkey=error").Funcs(bodyFunctions).Parse(string(source))
	if err != nil {
		return language{}, fmt.Errorf("reading %s: %w", bodyFile, err)
	}

	defined := []string{}

	for _, t := range body.Templates() {
		if t.Name() != bodyFile {
			defined = append(defined, t.Name())
		}
	}

	sort.Strings(defined)

	if err := sameNames(bodyFile, defined, k.bodies()); err != nil {
		return language{}, err
	}

	loaded.body = body

	return loaded, nil
}

func sameNames(where string, got, adapters []string) error {
	if slices.Equal(got, adapters) {
		return nil
	}

	return fmt.Errorf("%s holds the adapters %s, and %s declares %s", where, list(got), kindFile, list(adapters))
}

func decode(files fs.FS, file string, into interface{}) error {
	name := path.Base(file)

	source, err := fs.ReadFile(files, file)
	if err != nil {
		return fmt.Errorf("reading %s: %w", name, err)
	}

	document, err := yaml12.ToJSON(source)
	if err != nil {
		return fmt.Errorf("reading %s: %w", name, err)
	}

	var raw interface{}
	if err := json.Unmarshal(document, &raw); err != nil {
		return fmt.Errorf("reading %s: %w", name, err)
	}

	if err := refuseUnknownKeys(raw, reflect.TypeOf(into).Elem()); err != nil {
		return fmt.Errorf("reading %s: %w", name, err)
	}

	decoder := json.NewDecoder(bytes.NewReader(document))
	decoder.UseNumber()

	if err := decoder.Decode(into); err != nil {
		return fmt.Errorf("reading %s: %w", name, err)
	}

	return nil
}

func refuseUnknownKeys(value interface{}, shape reflect.Type) error {
	switch typed := value.(type) {
	case nil:
		return fmt.Errorf("it carries no value")
	case []interface{}:
		if shape.Kind() != reflect.Slice {
			return nil
		}

		for i, item := range typed {
			if err := refuseUnknownKeys(item, shape.Elem()); err != nil {
				return fmt.Errorf("entry %d: %w", i, err)
			}
		}
	case map[string]interface{}:
		return refuseUnknownFields(typed, shape)
	}

	return nil
}

func refuseUnknownFields(fields map[string]interface{}, shape reflect.Type) error {
	shapes := map[string]reflect.Type{}

	if shape.Kind() == reflect.Struct {
		for i := range shape.NumField() {
			if name, _, _ := strings.Cut(shape.Field(i).Tag.Get("json"), ","); name != "" {
				shapes[name] = shape.Field(i).Type
			}
		}
	}

	for _, key := range sortedKeys(fields) {
		inner := reflect.TypeFor[interface{}]()

		switch shape.Kind() {
		case reflect.Struct:
			known, ok := shapes[key]
			if !ok {
				return fmt.Errorf("it carries the key %q, the keys are %s", key, list(sortedKeys(shapes)))
			}

			inner = known
		case reflect.Map:
			inner = shape.Elem()
		}

		if err := refuseUnknownKeys(fields[key], inner); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
	}

	return nil
}

func (k Kind) check() error {
	if k.Settings != nil && len(k.Settings) == 0 {
		return errEmptySpec
	}

	if k.IsFunction() {
		return k.checkFunction()
	}

	if k.Undo != "" || k.Answers != "" || k.Shows != nil || len(k.Takes) > 0 {
		return fmt.Errorf("it holds undo, takes, answers or shows and no function, these keys belong to a kind with a function")
	}

	for _, name := range sortedKeys(k.Settings) {
		if err := checkSetting(name, k.Settings[name]); err != nil {
			return fmt.Errorf("setting %q: %w", name, err)
		}
	}

	if len(k.Methods) == 0 {
		return fmt.Errorf("it names no methods, a port without a method does nothing")
	}

	if len(k.Adapters) == 0 {
		return fmt.Errorf("it names no adapters, a port nobody can build is a port nobody can use")
	}

	for i, method := range k.Methods {
		if err := k.checkMethod(method); err != nil {
			return fmt.Errorf("method %d: %w", i, err)
		}
	}

	for _, name := range sortedKeys(k.Adapters) {
		if err := k.checkAdapter(name, k.Adapters[name]); err != nil {
			return fmt.Errorf("adapter %q: %w", name, err)
		}
	}

	return nil
}

func checkSetting(name string, setting Setting) error {
	if slices.Contains(sortedKeys(rustScalars), name) || name == "port" {
		return fmt.Errorf("the name already has another meaning in %s", kindFile)
	}

	named := 0

	for _, value := range []string{setting.OneProperty, setting.EveryProperty, setting.Type} {
		if value != "" {
			named++
		}
	}

	if named != 1 {
		return fmt.Errorf("it names oneProperty, everyProperty or type, exactly one of them")
	}

	if setting.Type == settingOfTheProgram {
		return nil
	}

	if setting.Type != "" {
		return fmt.Errorf("its type is %q, the only type of a kind without a function is %s", setting.Type, settingOfTheProgram)
	}

	if held := setting.OneProperty + setting.EveryProperty; !slices.Contains(propertyTypes(), held) {
		return fmt.Errorf("it holds %q, a property is one of %s", held, list(propertyTypes()))
	}

	return nil
}

func (k Kind) checkMethod(method Method) error {
	if !rustname.IsSnakeIdent(method.Name) {
		return fmt.Errorf("its name is %q, a name is lowercase letters, digits and underscores", method.Name)
	}

	for i, argument := range method.Takes {
		if !rustname.IsSnakeIdent(argument.Name) {
			return fmt.Errorf("argument %d of %s: its name is %q, a name is lowercase letters, digits and underscores", i, method.Name, argument.Name)
		}

		if err := k.checkType(argument.Type); err != nil {
			return fmt.Errorf("argument %s of %s: %w", argument.Name, method.Name, err)
		}

		if k.Settings[argument.Type].Type == settingOfTheProgram {
			return fmt.Errorf("argument %s of %s: its type is an entry below settings, a method only answers it", argument.Name, method.Name)
		}
	}

	if err := k.checkType(method.Answers); err != nil {
		return fmt.Errorf("the answer of %s: %w", method.Name, err)
	}

	return nil
}

func (k Kind) checkType(name string) error {
	types := append(sortedKeys(k.Settings), sortedKeys(rustScalars)...)
	if slices.Contains(types, name) {
		return nil
	}

	return fmt.Errorf("its type is %q, a type is one of %s", name, list(types))
}

func (k Kind) checkAdapter(name string, adapter Adapter) error {
	if !rustname.IsSnakeIdent(name) {
		return fmt.Errorf("a name is lowercase letters, digits and underscores")
	}

	if adapter.Settings != nil && len(adapter.Settings) == 0 {
		return errEmptySpec
	}

	if _, taken := k.Settings[name]; taken && len(adapter.Settings) > 0 {
		return fmt.Errorf("its settings sit below the name %q, which a setting of the kind already takes", name)
	}

	for _, setting := range sortedKeys(adapter.Settings) {
		if held := adapter.Settings[setting]; !slices.Contains(adapterSettingTypes(), held) {
			return fmt.Errorf("setting %q: its type is %q, a type is one of %s", setting, held, list(adapterSettingTypes()))
		}
	}

	for _, setting := range sortedKeys(adapter.Needs) {
		if k.Settings[setting].EveryProperty == "" {
			return fmt.Errorf("it needs properties of %q, which is not a setting with everyProperty", setting)
		}

		if len(adapter.Needs[setting]) == 0 {
			return fmt.Errorf("it needs no property of %q", setting)
		}
	}

	for _, setting := range sortedKeys(adapter.Config) {
		field := adapter.Config[setting]

		if !slices.Contains(cellmanifest.FieldTypes(), field.Type) {
			return fmt.Errorf("config %q: its type is %q, a type is one of %s", setting, field.Type, list(cellmanifest.FieldTypes()))
		}

		if err := k.checkPlaceholders(name, setting, field); err != nil {
			return fmt.Errorf("config %q: %w", setting, err)
		}

		if field.Description == "" {
			return fmt.Errorf("config %q: it carries no description", setting)
		}

		limit := cellmanifest.TimeLimit(name)
		limit.Description = field.Description

		isTimeLimit := setting == cellmanifest.TimeLimitField && field == limit
		if field.Wiring != "" && !isTimeLimit {
			return fmt.Errorf("config %q: only the config %s has the key wiring, with wiring: %s and type: %s and without default and required", setting, cellmanifest.TimeLimitField, limit.Wiring, limit.Type)
		}

		if !isTimeLimit && field.Required == (field.Default != nil) {
			return fmt.Errorf("config %q: it is required or it carries a default, exactly one of them", setting)
		}

		if field.Required && field.Type != cellmanifest.FieldTypeString {
			return fmt.Errorf("config %q: it is required and of type %s, only a %s is required", setting, field.Type, cellmanifest.FieldTypeString)
		}
	}

	return nil
}

func (k Kind) checkCases() error {
	names := map[string]bool{}
	covered := map[string]bool{}

	for i, c := range k.cases {
		if c.Name == "" || names[c.Name] {
			return fmt.Errorf("case %d carries the name %q, each case has its own name", i, c.Name)
		}

		names[c.Name] = true
		covered[c.Adapter] = true

		if err := k.checkCase(c); err != nil {
			return fmt.Errorf("case %q: %w", c.Name, err)
		}
	}

	for _, name := range sortedKeys(k.Adapters) {
		if !covered[name] {
			return fmt.Errorf("no case runs the adapter %q, each adapter has a case", name)
		}
	}

	return nil
}

func (k Kind) checkCase(c Case) error {
	adapter, known := k.Adapters[c.Adapter]
	if !known {
		return fmt.Errorf("it runs the adapter %q, the adapters are %s", c.Adapter, list(sortedKeys(k.Adapters)))
	}

	required := map[string]bool{}
	for name, field := range adapter.Config {
		required[name] = field.Default == nil
	}

	for name, setting := range k.Settings {
		if setting.Type == settingOfTheProgram {
			required[name] = true
		}
	}

	for _, setting := range sortedKeys(c.Config) {
		if _, declared := required[setting]; !declared {
			return fmt.Errorf("it configures %q, the adapter %s reads %s", setting, c.Adapter, list(sortedKeys(required)))
		}
	}

	for _, setting := range sortedKeys(required) {
		if _, configured := c.Config[setting]; required[setting] && !configured {
			return fmt.Errorf("it leaves out %q, which the adapter %s requires", setting, c.Adapter)
		}
	}

	if len(c.Calls) == 0 {
		return fmt.Errorf("it calls no method")
	}

	for i, call := range c.Calls {
		if err := k.checkCall(call); err != nil {
			return fmt.Errorf("call %d: %w", i, err)
		}
	}

	return nil
}

func (k Kind) checkCall(call Call) error {
	names := []string{}

	for _, method := range k.Methods {
		names = append(names, method.Name)

		if method.Name != call.Method {
			continue
		}

		arguments := []string{}
		for _, argument := range method.Takes {
			arguments = append(arguments, argument.Name)
		}

		sort.Strings(arguments)

		if got := sortedKeys(call.Takes); !slices.Equal(got, arguments) {
			return fmt.Errorf("it passes %s, the method %s takes %s", list(got), method.Name, list(arguments))
		}

		expectations := 0

		for _, named := range []bool{call.Answers != nil, call.Random != "", call.Refuses != ""} {
			if named {
				expectations++
			}
		}

		if expectations != 1 {
			return fmt.Errorf("it names answers, random or refuses, exactly one of them")
		}

		if call.Random != "" && (method.Answers != scalarString || k.Fails) {
			return fmt.Errorf("it expects a random text, and the method %s answers %s", method.Name, method.Answers)
		}

		if call.Refuses != "" && !k.Fails {
			return fmt.Errorf("it refuses, and %s never says that the kind fails", kindFile)
		}

		return nil
	}

	return fmt.Errorf("it calls %q, the methods are %s", call.Method, list(names))
}

func (t Table) Names() []string {
	return sortedKeys(t.kinds)
}

func (t Table) where(holds func(Kind) bool) Table {
	kept := Table{kinds: map[string]Kind{}}

	for name, kind := range t.kinds {
		if holds(kind) {
			kept.kinds[name] = kind
		}
	}

	return kept
}

func (t Table) Kind(name string) (Kind, bool) {
	kind, known := t.kinds[name]

	return kind, known
}

func (k Kind) FunctionCases() []FunctionCase { return k.functionCases }

func list(values []string) string {
	if len(values) == 0 {
		return "none"
	}

	return strings.Join(values, ", ")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	return keys
}
