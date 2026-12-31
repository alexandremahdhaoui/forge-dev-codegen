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

package configgen

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	goyaml "gopkg.in/yaml.v3"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/surface"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type Type string

const (
	TypeString   Type = "string"
	TypeInt      Type = "int"
	TypeBool     Type = "bool"
	TypeDuration Type = "duration"
	TypeEnum     Type = "enum"
	TypeList     Type = "list"
	TypeMap      Type = "map"
	TypeRecords  Type = "records"
)

const SpecFile = "zz_generated_config_spec.yaml"

const (
	shortestSecret     = 8
	firstInexactNumber = 1 << 53
)

const (
	formatConfigFile = cellmanifest.FormatConfigFile
	formatDuration   = cellmanifest.FormatDuration
)

type Condition struct {
	Key    string `json:"key"`
	Equals string `json:"equals"`
}

type Key struct {
	Name           string
	Type           Type
	Env            string
	Flag           string
	Default        string
	DefaultList    []string
	DefaultMap     map[string]string
	Values         []string
	Fields         []string
	OptionalFields []string
	Doc            string
	Help           string
	Required       bool
	RequiredWhen   *Condition
	Secret         bool
	Shortest       int
	Filled         bool
	ConfigFile     bool
	InFile         bool
	LocatesFile    bool
	General        bool
	Spare          bool
	Commands       []string
	ArgumentOf     []string
	Argument       bool
	Hidden         bool
	Lacks          []Key

	ListenProtocol string
}

type Binary struct {
	Name     string
	Commands []string
	Config   []Key
	Resolved []Key
}

type document struct {
	Components struct {
		Schemas map[string]json.RawMessage `json:"schemas"`
	} `json:"components"`
}

type schema struct {
	Type       string           `json:"type"`
	Properties map[string]Entry `json:"properties"`
	Required   []string         `json:"required"`
	XCommands  []string         `json:"x-commands"`
}

type property struct {
	Type                 string          `json:"type"`
	Format               string          `json:"format"`
	Description          string          `json:"description"`
	Default              any             `json:"default"`
	Enum                 []any           `json:"enum"`
	MinLength            *int            `json:"minLength"`
	Items                json.RawMessage `json:"items"`
	AdditionalProperties json.RawMessage `json:"additionalProperties"`
	XEnv                 string          `json:"x-env"`
	XFlag                string          `json:"x-flag"`
	XSecret              bool            `json:"x-secret"`
	XRequiredWhen        json.RawMessage `json:"x-required-when"`
	XCommands            []string        `json:"x-commands"`
	XArgumentOf          []string        `json:"x-argument-of"`
	XGeneral             bool            `json:"x-general"`
	XListenProtocol      string          `json:"x-listen-protocol"`
}

type entry struct {
	Type string `json:"type"`
}

type record struct {
	Type       string           `json:"type"`
	Properties map[string]Entry `json:"properties"`
	Required   []string         `json:"required"`
}

type recordField struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

var (
	reference    = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)\}`)
	duration     = regexp.MustCompile(`^\d+(\.\d+)?(ns|us|ms|s|m|h)$`)
	variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	flagName     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
)

func IsDuration(raw string) bool { return duration.MatchString(raw) }

func FromOpenAPI(doc []byte, binaryName string) (Binary, error) {
	raw, err := yaml12.ToJSON(doc)
	if err != nil {
		return Binary{}, fmt.Errorf("parsing the OpenAPI document: %w", err)
	}

	if err := RefuseASecondDocument(doc); err != nil {
		return Binary{}, fmt.Errorf("reading the OpenAPI document: %w", err)
	}

	var d document
	if err := DecodeKnownKeys(raw, &d); err != nil {
		return Binary{}, fmt.Errorf("parsing the OpenAPI document: %w", err)
	}

	spec, ok := d.Components.Schemas["Spec"]
	if !ok {
		return Binary{}, refusal.At(fmt.Errorf("looking up components.schemas.Spec: no Spec schema, nothing decides the config keys"), "components", "schemas")
	}

	b, err := FromSchema(spec, binaryName, "properties")

	return b, refusal.At(err, "components", "schemas", "Spec")
}

func FromSchema(raw json.RawMessage, binaryName, block string) (Binary, error) {
	var spec schema
	if err := Decode(raw, &spec); err != nil {
		return Binary{}, fmt.Errorf("reading the Spec schema: %w", err)
	}

	mistakes := []error{}

	for i, name := range spec.Required {
		if _, ok := spec.Properties[name]; !ok {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("reading the Spec schema: required names %q, which properties does not declare", name), "required", i))
		}
	}

	keys := make([]Key, 0, len(spec.Properties))

	for _, name := range sortedNames(spec.Properties) {
		key, err := keyOf(name, spec.Properties[name], binaryName, slices.Contains(spec.Required, name))
		if err != nil {
			key = Key{Name: name}
		}

		keys = append(keys, key)
		mistakes = append(mistakes, refusal.At(atKey(name, err), block))
	}

	for i, key := range keys {
		if key.isRight() {
			mistakes = append(mistakes, refusal.At(atKey(key.Name, checkAmong(key, keys[:i], keys)), block))
		}
	}

	mistakes = append(mistakes, refusal.At(checkCommandNames(spec.XCommands), "x-commands"))

	if err := errors.Join(mistakes...); err != nil {
		return Binary{}, err
	}

	b, err := resolve(Binary{Name: binaryName, Commands: spec.XCommands, Config: keys})
	if err != nil {
		return Binary{}, refusal.At(err, block)
	}

	return b, refusal.At(checkCommands(b), block)
}

func (k Key) isRight() bool { return k.Type != "" }

func CheckKey(name string, raw json.RawMessage, required bool) error {
	_, err := keyOf(name, Entry(raw), "", required)

	return err
}

func atKey(name string, err error) error {
	if err == nil {
		return nil
	}

	return refusal.At(fmt.Errorf("mapping key %q: %w", name, err), name)
}

func RefuseASecondDocument(doc []byte) error {
	decoder := goyaml.NewDecoder(bytes.NewReader(doc))

	var first, second goyaml.Node

	err := decoder.Decode(&first)
	if errors.Is(err, io.EOF) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("parsing the document: %w", err)
	}

	if err := decoder.Decode(&second); !errors.Is(err, io.EOF) {
		return fmt.Errorf("the file holds a second document after ---, one file is one document")
	}

	return nil
}

func DecodeKnownKeys(raw json.RawMessage, into any) error {
	if err := checkTypesBelow("", raw, reflect.TypeOf(into).Elem()); err != nil {
		return err
	}

	return json.Unmarshal(raw, into)
}

func checkTypesBelow(path string, raw json.RawMessage, wanted reflect.Type) error {
	if wanted.Kind() == reflect.Pointer {
		wanted = wanted.Elem()
	}

	readsItself := reflect.PointerTo(wanted).Implements(reflect.TypeFor[json.Unmarshaler]())

	switch {
	case !readsItself && wanted.Kind() == reflect.Slice:
		return checkTypesOfEntries(path, raw, wanted.Elem())
	case !readsItself && (wanted.Kind() == reflect.Map || wanted.Kind() == reflect.Struct):
		return checkTypesOfKeys(path, raw, wanted)
	default:
		return wrongTypeOf(path, json.Unmarshal(raw, reflect.New(wanted).Interface()), nil, "true or false")
	}
}

func checkTypesOfEntries(path string, raw json.RawMessage, wanted reflect.Type) error {
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return wrongTypeOf(path, err, nil, "")
	}

	mistakes := make([]error, 0, len(entries))
	for i, entry := range entries {
		mistakes = append(mistakes, refusal.At(checkTypesBelow(fmt.Sprintf("%s[%d]", path, i), entry, wanted), i))
	}

	return errors.Join(mistakes...)
}

func checkTypesOfKeys(path string, raw json.RawMessage, wanted reflect.Type) error {
	fields := map[string]reflect.Type{}
	if wanted.Kind() == reflect.Struct {
		fields = typesOfFields(wanted)
	}

	var entries map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return wrongTypeOf(path, err, sortedNames(fields), "")
	}

	mistakes := []error{}

	for _, name := range sortedNames(entries) {
		held, isField := fields[name]
		if wanted.Kind() == reflect.Map {
			held, isField = wanted.Elem(), true
		}

		if isField {
			mistakes = append(mistakes, refusal.At(checkTypesBelow(strings.TrimPrefix(path+"."+name, "."), entries[name], held), name))
		}
	}

	return errors.Join(mistakes...)
}

func typesOfFields(of reflect.Type) map[string]reflect.Type {
	types := map[string]reflect.Type{}

	for _, field := range reflect.VisibleFields(of) {
		if name, _, _ := strings.Cut(field.Tag.Get("json"), ","); name != "" {
			types[name] = field.Type
		}
	}

	return types
}

type Entry json.RawMessage

func (e *Entry) UnmarshalJSON(raw []byte) error {
	*e = slices.Clone(raw)

	return nil
}

func (e Entry) Decode(into any) error {
	if holdsNothing(json.RawMessage(e)) {
		return errors.New("it has no value")
	}

	return Decode(json.RawMessage(e), into)
}

func Decode(raw json.RawMessage, into any) error {
	types := typesOfFields(reflect.TypeOf(into).Elem())
	known := sortedNames(types)

	var present map[string]json.RawMessage
	if err := json.Unmarshal(raw, &present); err != nil {
		return wrongType("", err, known)
	}

	mistakes := []error{}

	for _, name := range sortedNames(present) {
		wanted, isKnown := types[name]
		if !isKnown {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("unknown key %q, the keys are %s", name, strings.Join(known, ", ")), name))

			continue
		}

		err := checkType(name, present[name], wanted)
		if err == nil {
			err = refuseNothing(name, present[name])
		}

		mistakes = append(mistakes, refusal.At(err, name))
	}

	if err := errors.Join(mistakes...); err != nil {
		return err
	}

	return json.Unmarshal(raw, into)
}

func checkType(path string, raw json.RawMessage, wanted reflect.Type) error {
	mistakes := []error{}

	switch {
	case wanted.Kind() == reflect.Map:
		var entries map[string]json.RawMessage
		if err := json.Unmarshal(raw, &entries); err != nil {
			return wrongType(path, err, nil)
		}

		for _, name := range sortedNames(entries) {
			mistakes = append(mistakes, refusal.At(checkEntryOf(path+"."+name, entries[name], wanted.Elem()), name))
		}
	case wanted.Kind() == reflect.Slice && wanted != reflect.TypeFor[json.RawMessage]():
		var entries []json.RawMessage
		if err := json.Unmarshal(raw, &entries); err != nil {
			return wrongType(path, err, nil)
		}

		for i, entry := range entries {
			mistakes = append(mistakes, refusal.At(checkEntryOf(fmt.Sprintf("%s[%d]", path, i), entry, wanted.Elem()), i))
		}
	default:
		if err := json.Unmarshal(raw, reflect.New(wanted).Interface()); err != nil {
			return wrongType(path, err, nil)
		}
	}

	return errors.Join(mistakes...)
}

func checkEntryOf(path string, raw json.RawMessage, wanted reflect.Type) error {
	if wanted.Kind() == reflect.Interface || wanted == reflect.TypeFor[Entry]() {
		return nil
	}

	if holdsNothing(raw) {
		return fmt.Errorf("key %q has no value", path)
	}

	return checkType(path, raw, wanted)
}

func holdsNothing(raw json.RawMessage) bool {
	var text string

	return json.Unmarshal(raw, &text) == nil && strings.TrimSpace(text) == ""
}

func refuseNothing(name string, raw json.RawMessage) error {
	if holdsNothing(raw) && (name != "default" || string(raw) == "null") {
		return fmt.Errorf("key %q has no value", name)
	}

	if name == "default" {
		return nil
	}

	switch string(raw) {
	case "false":
		return fmt.Errorf("key %q is false, a missing key means the same, so remove it", name)
	case "[]":
		return fmt.Errorf("%s lists no value", name)
	default:
		return nil
	}
}

func wrongType(path string, err error, known []string) error {
	return wrongTypeOf(path, err, known, "true")
}

func wrongTypeOf(path string, err error, known []string, boolean string) error {
	var wrong *json.UnmarshalTypeError
	if !errors.As(err, &wrong) {
		return err
	}

	held := map[string]string{
		"array": "a list", "bool": "a boolean", "object": "a map", "string": "a text",
	}[wrong.Value]

	if held == "" {
		held = "a number"
	}

	if path == "" {
		return fmt.Errorf("it holds %s, it takes a map with the keys %s", held, strings.Join(known, ", "))
	}

	taken := map[reflect.Kind]string{
		reflect.Bool: boolean, reflect.Float64: "a number", reflect.Int: "a whole number", reflect.Int64: "a whole number", reflect.Slice: "a list",
	}[wrong.Type.Kind()]

	switch {
	case wrong.Type.Kind() == reflect.String && (held == "a boolean" || held == "a number"):
		taken = "a text, so put it in quotes"
	case wrong.Type.Kind() == reflect.String:
		taken = "a text"
	case taken == "":
		taken = "a map"
	}

	return fmt.Errorf("key %q holds %s, it takes %s", path, held, taken)
}

func sortedNames[T any](from map[string]T) []string {
	names := make([]string, 0, len(from))
	for name := range from {
		names = append(names, name)
	}

	sort.Strings(names)

	return names
}

func keyOf(name string, declared Entry, binaryName string, required bool) (Key, error) {
	var p property
	if err := declared.Decode(&p); err != nil {
		return Key{}, err
	}

	if err := CheckType(p.Type); err != nil {
		return Key{}, err
	}

	if p.XEnv != "" && !variableName.MatchString(p.XEnv) {
		return Key{}, refusal.At(fmt.Errorf("x-env %q is no name of an environment variable, use letters, digits and underscores", p.XEnv), "x-env")
	}

	if p.XFlag != "" && !flagName.MatchString(p.XFlag) {
		return Key{}, refusal.At(fmt.Errorf("x-flag %q is no name of a flag, use letters, digits and dashes", p.XFlag), "x-flag")
	}

	shortest := 0

	if p.XSecret {
		if err := CheckSecret(p.Type, p.Format, p.Enum); err != nil {
			return Key{}, err
		}

		shortest = shortestSecret

		if p.MinLength != nil {
			shortest = *p.MinLength
		}

		if shortest < shortestSecret {
			return Key{}, refusal.At(fmt.Errorf("minLength %d is too short, a config secret has at least %d characters", shortest, shortestSecret), "minLength")
		}
	}

	t, err := keyType(p)
	if err != nil {
		return Key{}, err
	}

	if err := checkListenProtocol(p); err != nil {
		return Key{}, refusal.At(err, "x-listen-protocol")
	}

	if t != TypeString && !required && p.Default == nil {
		return Key{}, fmt.Errorf("a key of type %s needs required: true or a default, an empty text is no %s", t, t)
	}

	if required && p.Default != nil {
		return Key{}, fmt.Errorf("it sits in required and carries a default, a required key never reads its default")
	}

	key := Key{
		Name:       name,
		Type:       t,
		Flag:       p.XFlag,
		Env:        p.XEnv,
		Doc:        OneLine(p.Description),
		Help:       strings.TrimSpace(p.Description),
		Required:   required,
		Secret:     p.XSecret,
		Shortest:   shortest,
		Filled:     p.MinLength != nil && !p.XSecret || p.XSecret && required,
		ConfigFile: p.Format == formatConfigFile,
		Commands:   p.XCommands,
		ArgumentOf: p.XArgumentOf,
		General:    p.XGeneral,

		ListenProtocol: p.XListenProtocol,
	}

	if t == TypeRecords {
		if err := checkRecords(p); err != nil {
			return Key{}, err
		}

		key.Fields, key.OptionalFields, err = recordFields(p.Items)

		return key, refusal.At(err, "items")
	}

	if key.Flag == "" {
		key.Flag = strings.ReplaceAll(rustname.Snake(name), "_", "-")
	}

	if key.Env == "" {
		key.Env = rustname.Upper(binaryName) + "_" + rustname.Upper(name)
	}

	if p.XRequiredWhen != nil {
		key.RequiredWhen = &Condition{}
		if err := Decode(p.XRequiredWhen, key.RequiredWhen); err != nil {
			return Key{}, refusal.At(fmt.Errorf("reading x-required-when: %w", err), "x-required-when")
		}
	}

	if t == TypeEnum {
		if key.Values, err = enumValues(p.Enum); err != nil {
			return Key{}, refusal.At(err, "enum")
		}
	}

	key, err = withDefault(key, p.Default)

	return key, refusal.At(err, "default")
}

func checkRecords(p property) error {
	for _, misplaced := range []struct {
		key     string
		present bool
	}{
		{"x-env", p.XEnv != ""},
		{"x-flag", p.XFlag != ""},
		{"x-argument-of", len(p.XArgumentOf) > 0},
		{"x-required-when", p.XRequiredWhen != nil},
	} {
		if misplaced.present {
			return refusal.At(fmt.Errorf("%s is not allowed on a list of objects, only the config file can set such a list", misplaced.key), misplaced.key)
		}
	}

	if list, isList := p.Default.([]any); p.Default != nil && (!isList || len(list) > 0) {
		return refusal.At(fmt.Errorf("the default of a list of objects must be []"), "default")
	}

	return nil
}

func recordFields(raw json.RawMessage) (all, optional []string, _ error) {
	var declared record
	if err := Decode(raw, &declared); err != nil {
		return nil, nil, fmt.Errorf("reading the items: %w", err)
	}

	if len(declared.Properties) == 0 {
		return nil, nil, fmt.Errorf("the items have type: object, so they need the key properties")
	}

	mistakes := []error{}

	for i, name := range declared.Required {
		if _, isDeclared := declared.Properties[name]; !isDeclared {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("required names %q, which properties does not declare", name), "required", i))
		}
	}

	names := sortedNames(declared.Properties)

	for i, name := range names {
		err := checkRecordField(name, declared.Properties[name], names[:i])
		mistakes = append(mistakes, refusal.At(err, "properties", name))
	}

	optional = slices.DeleteFunc(slices.Clone(names), func(name string) bool { return slices.Contains(declared.Required, name) })

	return names, optional, errors.Join(mistakes...)
}

func checkRecordField(name string, raw Entry, earlier []string) error {
	var field recordField
	if err := raw.Decode(&field); err != nil {
		return fmt.Errorf("reading the property %q: %w", name, err)
	}

	same := slices.IndexFunc(earlier, func(other string) bool { return fieldName(other) == fieldName(name) })

	switch {
	case field.Type != "string":
		return refusal.At(fmt.Errorf("the property %q has the type %q, only type: string is supported in a list of objects", name, field.Type), "type")
	case !rustname.IsFieldName(name) || surface.Camel(name) != name:
		return fmt.Errorf("the property %q needs a name in camel case", name)
	case same != -1:
		return fmt.Errorf("the properties %q and %q both give the field %s", earlier[same], name, fieldName(name))
	default:
		return nil
	}
}

func checkListenProtocol(p property) error {
	switch {
	case p.XListenProtocol == "":
		return nil
	case p.Type != "string" || p.Enum != nil || p.Format != "" || p.XSecret:
		return fmt.Errorf("x-listen-protocol needs type: string without enum, without format and without x-secret, an address is a plain text such as 0.0.0.0:7777")
	case p.XListenProtocol != cellmanifest.ProtocolTCP && p.XListenProtocol != cellmanifest.ProtocolUDP:
		return fmt.Errorf("x-listen-protocol %q is no protocol, the protocols are %s and %s", p.XListenProtocol, cellmanifest.ProtocolTCP, cellmanifest.ProtocolUDP)
	default:
		return nil
	}
}

func CheckType(kind string) error {
	if !slices.Contains([]string{"string", "integer", "boolean", "array", "object"}, kind) {
		return refusal.At(fmt.Errorf("type %q is not a config type; string, integer, boolean, array or object", kind), "type")
	}

	return nil
}

func CheckSecret(kind, format string, enum []any) error {
	if kind != "string" || format != "" || enum != nil {
		return refusal.At(fmt.Errorf("x-secret needs type: string without enum and without format, a config secret is a text that nobody can guess"), "x-secret")
	}

	return nil
}

func keyType(p property) (Type, error) {
	for _, misplaced := range []struct {
		key     string
		present bool
		on      string
	}{
		{"format", p.Format != "", "string"},
		{"enum", p.Enum != nil, "string"},
		{"minLength", p.MinLength != nil, "string"},
		{"items", p.Items != nil, "array"},
		{"additionalProperties", p.AdditionalProperties != nil, "object"},
	} {
		if misplaced.present && p.Type != misplaced.on {
			return "", refusal.At(fmt.Errorf("%s generates nothing on a key of type %q", misplaced.key, p.Type), misplaced.key)
		}
	}

	switch p.Type {
	case "string":
		return stringType(p)
	case "integer":
		return TypeInt, nil
	case "boolean":
		return TypeBool, nil
	case "array":
		if holdsObjects(p.Items) {
			return TypeRecords, nil
		}

		return TypeList, refusal.At(checkEntry(p.Items, "a list needs the key items with type: string below", "a list holds strings only, its items have"), "items")
	default:
		return TypeMap, refusal.At(checkEntry(p.AdditionalProperties, "a map needs the key additionalProperties with type: string below", "a map holds strings only, its entries have"), "additionalProperties")
	}
}

func holdsObjects(items json.RawMessage) bool {
	var held entry

	return json.Unmarshal(items, &held) == nil && held.Type == "object"
}

func stringType(p property) (Type, error) {
	switch {
	case p.Enum != nil && p.Format != "":
		return "", fmt.Errorf("enum and format exclude each other")
	case p.MinLength != nil && (p.Enum != nil || p.Format == formatDuration):
		return "", fmt.Errorf("minLength generates nothing on an enum or a duration, both refuse an empty text")
	case p.MinLength != nil && *p.MinLength != 1 && !p.XSecret:
		return "", fmt.Errorf("minLength %d generates nothing, minLength: 1 refuses an empty text", *p.MinLength)
	case p.Enum != nil:
		return TypeEnum, nil
	case p.Format == formatDuration:
		return TypeDuration, nil
	case p.Format == "" || p.Format == formatConfigFile:
		return TypeString, nil
	default:
		return "", refusal.At(fmt.Errorf("format %q generates nothing, the formats are %s, %s", p.Format, formatConfigFile, formatDuration), "format")
	}
}

func checkEntry(raw json.RawMessage, missing, wrong string) error {
	if raw == nil {
		return fmt.Errorf("%s", missing)
	}

	var e entry
	if err := Decode(raw, &e); err != nil {
		return fmt.Errorf("reading the entry type: %w", err)
	}

	if e.Type != "string" {
		return refusal.At(fmt.Errorf("%s the type %q", wrong, e.Type), "type")
	}

	return nil
}

func enumValues(raw []any) ([]string, error) {
	values, err := stringsOf("enum", raw)
	if err != nil {
		return nil, err
	}

	for i, value := range values {
		for _, earlier := range values[:i] {
			if strings.EqualFold(earlier, value) {
				return nil, fmt.Errorf("enum values %q and %q are equal, letter case is ignored", earlier, value)
			}
		}
	}

	return values, nil
}

func stringsOf(owner string, raw []any) ([]string, error) {
	values := make([]string, 0, len(raw))

	for _, v := range raw {
		value, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("%s holds %v, which is not a string, put it in quotes", owner, v)
		}

		values = append(values, value)
	}

	return values, nil
}

func withDefault(key Key, raw any) (Key, error) {
	if raw == nil {
		return key, nil
	}

	var err error

	switch key.Type {
	case TypeList:
		list, ok := raw.([]any)
		if !ok {
			return Key{}, fmt.Errorf("default %v is not a list", raw)
		}

		if key.DefaultList, err = stringsOf("default", list); err != nil {
			return Key{}, err
		}

		return key, refuseReferences(key.DefaultList)
	case TypeMap:
		entries, ok := raw.(map[string]any)
		if !ok {
			return Key{}, fmt.Errorf("default %v is not a map", raw)
		}

		key.DefaultMap = map[string]string{}

		for _, name := range sortedNames(entries) {
			value, err := stringsOf("default", []any{entries[name]})
			if err != nil {
				return Key{}, err
			}

			key.DefaultMap[name] = value[0]

			if err := refuseReferences(value); err != nil {
				return Key{}, err
			}
		}

		return key, nil
	}

	if key.Type != TypeInt && key.Type != TypeBool {
		if _, err := stringsOf("default", []any{raw}); err != nil {
			return Key{}, err
		}
	}

	if key.Default, err = defaultString(raw); err != nil {
		return Key{}, err
	}

	return key, checkDefault(key)
}

func refuseReferences(values []string) error {
	for _, value := range values {
		if reference.MatchString(value) {
			return fmt.Errorf("default %q names a key, only the default of a string key can do so", value)
		}
	}

	return nil
}

func defaultString(v any) (string, error) {
	switch d := v.(type) {
	case string:
		return d, nil
	case bool:
		return fmt.Sprintf("%t", d), nil
	case float64:
		if math.Abs(d) >= firstInexactNumber {
			return "", fmt.Errorf("default %.0f can lose a digit, a whole number from 2^53 on needs quotes", d)
		}

		if d != float64(int64(d)) {
			return "", fmt.Errorf("default %v is not an integer", d)
		}

		return fmt.Sprintf("%d", int64(d)), nil
	default:
		return "", fmt.Errorf("default %v has no string form", v)
	}
}

func checkDefault(key Key) error {
	if key.Filled && key.Default == "" {
		return fmt.Errorf("default %q is empty and minLength: 1 refuses an empty text", key.Default)
	}

	if utf8.RuneCountInString(key.Default) < key.Shortest && len(key.References()) == 0 {
		return fmt.Errorf("the default is shorter than %d characters, which the loader refuses for a config secret", key.Shortest)
	}

	switch key.Type {
	case TypeInt:
		if _, err := strconv.ParseInt(key.Default, 10, 64); err != nil {
			return fmt.Errorf("default %q is not an integer", key.Default)
		}
	case TypeBool:
		if _, err := strconv.ParseBool(key.Default); err != nil {
			return fmt.Errorf("default %q is not a boolean", key.Default)
		}
	case TypeDuration:
		if !duration.MatchString(key.Default) {
			return fmt.Errorf("default %q is not one number with a unit among ns, us, ms, s, m, h", key.Default)
		}
	case TypeEnum:
		if !slices.Contains(key.Values, key.Default) {
			return fmt.Errorf("default %q is not one of %s", key.Default, strings.Join(key.Values, ", "))
		}
	}

	return nil
}

func checkAmong(key Key, earlier, all []Key) error {
	for _, other := range earlier {
		if other.Env == key.Env && key.Env != "" {
			return fmt.Errorf("the environment variable %s already belongs to key %q", key.Env, other.Name)
		}

		if other.Flag == key.Flag && key.Flag != "" {
			return fmt.Errorf("the flag --%s already belongs to key %q", key.Flag, other.Name)
		}

		if fieldName(other.Name) == fieldName(key.Name) {
			return fmt.Errorf("the field %s already belongs to key %q", fieldName(key.Name), other.Name)
		}

		if other.ConfigFile && key.ConfigFile {
			return fmt.Errorf("format %s already belongs to key %q, a binary reads one config file", formatConfigFile, other.Name)
		}
	}

	if key.Type == TypeRecords && !slices.ContainsFunc(all, func(k Key) bool { return k.ConfigFile }) {
		return fmt.Errorf("only the config file can set a list of objects, so declare a key with format: %s", formatConfigFile)
	}

	if err := checkReferences(key, all); err != nil {
		return refusal.At(err, "default")
	}

	return refusal.At(checkCondition(key, all), "x-required-when")
}

func checkReferences(key Key, all []Key) error {
	for _, name := range key.References() {
		named, ok := find(all, name)
		if !ok {
			return fmt.Errorf("default %q names %q, which the Spec schema does not declare", key.Default, name)
		}

		if !named.isRight() {
			continue
		}

		if named.Type != TypeString {
			return fmt.Errorf("default %q names %q, which is a key of type %s, a default names string keys only", key.Default, name, named.Type)
		}

		if named.Secret && !key.Secret {
			return fmt.Errorf("default %q names %q, which carries x-secret, so this key needs x-secret as well", key.Default, name)
		}
	}

	return nil
}

func checkCondition(key Key, all []Key) error {
	when := key.RequiredWhen
	if when == nil {
		return nil
	}

	if key.Required {
		return fmt.Errorf("it sits in required and carries x-required-when, a key is required always or only when a choice picks it")
	}

	choice, ok := find(all, when.Key)
	if !ok {
		return fmt.Errorf("x-required-when names %q, which the Spec schema does not declare", when.Key)
	}

	if !choice.isRight() {
		return nil
	}

	if choice.RequiredWhen != nil {
		return fmt.Errorf(
			"x-required-when names %q, which itself carries x-required-when, a choice resolves before every key that waits on it",
			when.Key)
	}

	if choice.Type != TypeString && choice.Type != TypeEnum {
		return fmt.Errorf("x-required-when names %q, which is a %s key, a choice is a string", when.Key, choice.Type)
	}

	if when.Equals == "" {
		return fmt.Errorf("x-required-when names no value to equal")
	}

	if choice.Type == TypeEnum && !slices.Contains(choice.Values, when.Equals) {
		return fmt.Errorf("x-required-when waits for %q, the values of %s are %s", when.Equals, when.Key, strings.Join(choice.Values, ", "))
	}

	return nil
}

func find(keys []Key, name string) (Key, bool) {
	i := slices.IndexFunc(keys, func(k Key) bool { return k.Name == name })
	if i == -1 {
		return Key{}, false
	}

	return keys[i], true
}

func (k Key) References() []string {
	names := []string{}

	if k.Type != TypeString {
		return names
	}

	for _, match := range reference.FindAllStringSubmatch(k.Default, -1) {
		names = append(names, match[1])
	}

	return names
}

func (k Key) Needs() []string {
	named := k.References()
	if k.RequiredWhen != nil {
		named = append(named, k.RequiredWhen.Key)
	}

	needed := []string{}

	for _, name := range named {
		if !slices.Contains(needed, name) {
			needed = append(needed, name)
		}
	}

	return needed
}

func resolve(b Binary) (Binary, error) {
	order := []string{}

	var visit func(name string, path []string) error

	visit = func(name string, path []string) error {
		if slices.Contains(order, name) {
			return nil
		}

		if slices.Contains(path, name) {
			return refusal.At(fmt.Errorf("ordering the keys: %s", strings.Join(append(path, name), " needs ")), name)
		}

		key, _ := find(b.Config, name)

		for _, needed := range key.Needs() {
			if err := visit(needed, append(path, name)); err != nil {
				return err
			}
		}

		order = append(order, name)

		return nil
	}

	file := slices.IndexFunc(b.Config, func(k Key) bool { return k.ConfigFile })
	if file != -1 {
		if err := visit(b.Config[file].Name, nil); err != nil {
			return Binary{}, err
		}

		for i, key := range b.Config {
			b.Config[i].LocatesFile = slices.Contains(order, key.Name)
			b.Config[i].InFile = !b.Config[i].LocatesFile
		}
	}

	for _, waits := range []bool{false, true} {
		for _, key := range b.Config {
			if (key.RequiredWhen != nil) != waits {
				continue
			}

			if err := visit(key.Name, nil); err != nil {
				return Binary{}, err
			}
		}
	}

	for _, name := range order {
		key, _ := find(b.Config, name)
		b.Resolved = append(b.Resolved, key)
	}

	return b, nil
}
