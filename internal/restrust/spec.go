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

package restrust

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/pattern"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type document struct {
	Paths      map[string]map[string]json.RawMessage `json:"paths"`
	Components declaredComponents                    `json:"components"`
}

type schema struct {
	Types      typeNames         `json:"type"`
	Nullable   bool              `json:"nullable"`
	Ref        string            `json:"$ref"`
	Required   []string          `json:"required"`
	Properties map[string]schema `json:"properties"`
	Items      *schema           `json:"items"`
	Enum       []json.RawMessage `json:"enum"`
	MinLength  *int              `json:"minLength"`
	MaxLength  *int              `json:"maxLength"`
	Pattern    *string           `json:"pattern"`
	Format     string            `json:"format"`
	Minimum    *int64            `json:"minimum"`
	Maximum    *int64            `json:"maximum"`
	AllOf      []schema          `json:"allOf"`
	AnyOf      []schema          `json:"anyOf"`
	OneOf      []schema          `json:"oneOf"`

	AdditionalProperties json.RawMessage `json:"additionalProperties"`
}

type typeNames []string

func (t *typeNames) UnmarshalJSON(raw []byte) error {
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		*t = typeNames{single}

		return nil
	}

	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return errors.New("type holds neither a text nor a list of texts")
	}

	*t = many

	return nil
}

func (s schema) kind() (string, bool, error) {
	named := slices.DeleteFunc(slices.Clone(s.Types), func(name string) bool { return name == "null" })
	if len(named) > 1 {
		return "", false, refusal.At(fmt.Errorf("type lists %s, a property holds one type and null", joinLastWithAnd(named)), "type")
	}

	return strings.Join(named, ""), s.Nullable || len(named) < len(s.Types), nil
}

type content struct {
	Schema schema `json:"schema"`
}

type operation struct {
	OperationID string              `json:"operationId"`
	Auth        string              `json:"x-auth"`
	Parameters  []parameter         `json:"parameters"`
	RequestBody requestBody         `json:"requestBody"`
	Responses   map[string]response `json:"responses"`
}

type Field struct {
	Name     string
	Ident    string
	Optional bool
	Type     fieldType
}

type fieldType struct {
	Kind      string
	Ref       string
	Item      *fieldType
	Nullable  bool
	Bounds    Bounds
	Unnamed   string
	Unreached string
}

type TypeDef struct {
	Name   string
	Fields []Field

	Unnamed   string
	Unreached string
}

type Param struct {
	Name   string
	Ident  string
	Kind   string
	Bounds Bounds
}

type QueryParam struct {
	Name     string
	Ident    string
	Kind     string
	Required bool
	Bounds   Bounds
}

type Operation struct {
	ID            string
	Ident         string
	Method        string
	MethodLower   string
	Path          string
	Params        []Param
	Query         []QueryParam
	Body          string
	Response      string
	Status        int
	InvalidStatus int
	Auth          bool
	Stream        bool
}

type Spec struct {
	Types      []TypeDef
	Operations []Operation
}

var methods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

var keysOfControllers = []string{"x-controller", "x-ports", "x-secret", "x-store", "x-stream"}

const forgeDevSpecSchema = "Spec"

const AuthBearer = "bearer"

const (
	eventStreamContent = "text/event-stream"
	jsonContent        = "application/json"
)

var pathParamPattern = regexp.MustCompile(`\{([^}]+)\}`)

func checkName(what, name string) error {
	if rustname.IsSnakeIdent(rustname.Snake(name)) {
		return nil
	}

	return fmt.Errorf("reading %s %q: its snake form %q is not a name Rust can spell, use letters, digits and underscores and start with a letter", what, name, rustname.Snake(name))
}

func Parse(doc []byte) (*Spec, error) {
	var everything any
	if err := yaml.Unmarshal(doc, &everything); err != nil {
		return nil, fmt.Errorf("parsing the OpenAPI document: %w", err)
	}

	if err := configgen.RefuseASecondDocument(doc); err != nil {
		return nil, fmt.Errorf("reading the OpenAPI document: %w", err)
	}

	if err := refuseKeysOfControllers(everything, nil); err != nil {
		return nil, err
	}

	raw, err := yaml.YAMLToJSON(doc)
	if err != nil {
		return nil, fmt.Errorf("parsing the OpenAPI document: %w", err)
	}

	var parsed document
	if err := configgen.DecodeKnownKeys(raw, &parsed); err != nil {
		return nil, fmt.Errorf("parsing the OpenAPI document: %w", err)
	}

	unchecked := refuseUncheckedRules(everything)
	declared, wrongSchemas, wrongComponents := parsed.Components.read()
	types, wrongTypes := parseTypes(declared.Schemas)

	if wrongComponents != nil {
		return nil, errors.Join(unchecked, wrongSchemas, wrongTypes, wrongComponents)
	}

	operations, wrongOperations := parseOperations(parsed.Paths, declared, types)

	if err := errors.Join(unchecked, wrongSchemas, wrongTypes, wrongOperations); err != nil {
		return nil, err
	}

	return &Spec{Types: types, Operations: operations}, nil
}

func refuseKeysOfControllers(value any, place []string) error {
	mistakes := []error{}

	switch held := value.(type) {
	case map[string]any:
		for _, key := range sortedKeys(held) {
			mistake := refuseKeysOfControllers(held[key], append(slices.Clone(place), key))
			if slices.Contains(keysOfControllers, key) {
				mistake = fmt.Errorf("reading %s: the API document holds %s, stores, ports, controllers and streams stand in %s, and layout.calls names the method of an operation", strings.Join(place, "."), key, controllers.File)
			}

			mistakes = append(mistakes, refusal.At(mistake, key))
		}
	case []any:
		for at, item := range held {
			mistakes = append(mistakes, refusal.At(refuseKeysOfControllers(item, append(slices.Clone(place), fmt.Sprint(at))), at))
		}
	}

	return errors.Join(mistakes...)
}

func parseTypes(schemas map[string]schema) ([]TypeDef, error) {
	types := make([]TypeDef, 0, len(schemas))
	mistakes := []error{}

	for _, name := range sortedKeys(schemas) {
		if name == forgeDevSpecSchema {
			continue
		}

		t, err := parseType(name, schemas)
		types = append(types, t)
		mistakes = append(mistakes, refusal.At(err, "components", "schemas", name))
	}

	return types, errors.Join(mistakes...)
}

func parseType(name string, schemas map[string]schema) (TypeDef, error) {
	if err := checkName("schema", name); err != nil {
		return TypeDef{}, err
	}

	s := schemas[name]

	if s.Ref != "" {
		return TypeDef{}, refusal.At(fmt.Errorf("reading schema %q: it only refers to %q, name that schema where %q is used", name, s.Ref, name), "$ref")
	}

	kind, nullable, err := s.kind()
	if err != nil {
		return TypeDef{}, fmt.Errorf("reading schema %q: %w", name, err)
	}

	if kind != "object" && kind != "" {
		return TypeDef{}, refusal.At(fmt.Errorf("reading schema %q: only object schemas become types, got %q", name, kind), "type")
	}

	if nullable {
		return TypeDef{}, fmt.Errorf("reading schema %q: a type is never null, allow null on the property that uses the type", name)
	}

	fields, err := parseFields(name, s, schemas)
	beyondProperties := choicesOf(s)
	beyondProperties.AdditionalProperties = s.AdditionalProperties

	return TypeDef{
		Name: name, Fields: fields,
		Unnamed:   ruleInside(beyondProperties, schemas, nil, boundKeyword),
		Unreached: ruleInside(beyondProperties, schemas, nil, shapeKeyword),
	}, err
}

func parseFields(typeName string, s schema, schemas map[string]schema) ([]Field, error) {
	fields := make([]Field, 0, len(s.Properties))
	mistakes := []error{}

	for _, name := range sortedKeys(s.Properties) {
		if err := checkName("property", name); err != nil {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("reading schema %q: %w", typeName, err), "properties", name))

			continue
		}

		ft, err := parseFieldType(s.Properties[name], schemas)
		if err != nil {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("reading property %q of schema %q: %w", name, typeName, err), "properties", name))

			continue
		}

		fields = append(fields, Field{
			Name:     name,
			Ident:    rustname.RustIdent(name),
			Optional: !slices.Contains(s.Required, name),
			Type:     ft,
		})
	}

	return fields, errors.Join(mistakes...)
}

func parseBounds(s schema, ft fieldType) (Bounds, error) {
	enum, err := parseEnum(s, ft)
	if err != nil {
		return Bounds{}, refusal.At(err, "enum")
	}

	bounds := Bounds{Enum: enum, MinLength: s.MinLength, MaxLength: s.MaxLength, Format: s.Format, Minimum: s.Minimum, Maximum: s.Maximum}

	if err := errors.Join(checkLengths(s, ft), checkRange(s, ft)); err != nil {
		return Bounds{}, err
	}

	if s.Pattern == nil {
		return bounds, nil
	}

	if ft.Kind != "string" {
		return Bounds{}, refusal.At(fmt.Errorf("pattern is declared on a property of type %s, a pattern bounds a string property only", ft.Kind), "pattern")
	}

	bounds.Pattern, err = pattern.Parse(*s.Pattern)

	return bounds, refusal.At(err, "pattern")
}

func parseEnum(s schema, ft fieldType) ([]string, error) {
	if s.Enum != nil && ft.Kind != "string" {
		return nil, fmt.Errorf("enum is declared on a property of type %s, the engine checks an enum on a string property only", ft.Kind)
	}

	enum := make([]string, 0, len(s.Enum))
	listsNull := false

	for i, raw := range s.Enum {
		var decoded any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return nil, refusal.At(fmt.Errorf("reading enum value %s: %w", raw, err), i)
		}

		if decoded == nil && ft.Nullable {
			listsNull = true

			continue
		}

		value, isString := decoded.(string)
		if !isString {
			return nil, refusal.At(fmt.Errorf("enum value %s is not a string, every enum value of a string property is a string", raw), i)
		}

		enum = append(enum, value)
	}

	if s.Enum != nil && len(enum) == 0 {
		return nil, fmt.Errorf("enum is an empty list, an enum lists at least one value a request may carry")
	}

	if s.Enum != nil && ft.Nullable && !listsNull {
		return nil, fmt.Errorf("the type allows null and enum does not list null, add null to enum or remove it from the type")
	}

	return enum, nil
}

func checkLengths(s schema, ft fieldType) error {
	for _, bound := range []struct {
		keyword string
		value   *int
	}{{"minLength", s.MinLength}, {"maxLength", s.MaxLength}} {
		if bound.value == nil {
			continue
		}

		if ft.Kind != "string" {
			return refusal.At(fmt.Errorf("%s is declared on a property of type %s, a length bounds a string property only", bound.keyword, ft.Kind), bound.keyword)
		}

		if *bound.value < 0 {
			return refusal.At(fmt.Errorf("%s is %d, a length counts characters and is never below zero", bound.keyword, *bound.value), bound.keyword)
		}
	}

	if s.MinLength != nil && s.MaxLength != nil && *s.MinLength > *s.MaxLength {
		return refusal.At(fmt.Errorf("minLength %d is above maxLength %d, no value fits", *s.MinLength, *s.MaxLength), "minLength")
	}

	return nil
}

func parseFieldType(s schema, schemas map[string]schema) (fieldType, error) {
	ft, err := parseShape(s, schemas)
	if err != nil {
		return fieldType{}, err
	}

	if ft.Kind != "value" && ft.Kind != "map" {
		ft.Unnamed = ruleInside(choicesOf(s), schemas, nil, boundKeyword)
	}

	if ft.Kind != "value" {
		ft.Unreached = ruleInside(choicesOf(s), schemas, nil, shapeKeyword)
	}

	ft.Bounds, err = parseBounds(s, ft)

	return ft, err
}

func parseShape(s schema, schemas map[string]schema) (fieldType, error) {
	kind, nullable, err := s.kind()
	if err != nil {
		return fieldType{}, err
	}

	if s.Ref != "" {
		name, err := refName(s.Ref, schemas)
		if err != nil {
			return fieldType{}, err
		}

		return fieldType{Kind: "ref", Ref: name, Nullable: nullable}, nil
	}

	switch kind {
	case "string", "integer", "number", "boolean":
		return fieldType{Kind: kind, Nullable: nullable}, nil
	case "array":
		if s.Items == nil {
			return fieldType{}, fmt.Errorf("an array needs items")
		}

		item, err := parseFieldType(*s.Items, schemas)
		if err != nil {
			return fieldType{}, refusal.At(err, "items")
		}

		return fieldType{Kind: "array", Item: &item, Nullable: nullable}, nil
	case "object":
		return parseObject(s, nullable, schemas)
	default:
		return valueOf(s, nullable, schemas), nil
	}
}

func valueOf(s schema, nullable bool, schemas map[string]schema) fieldType {
	return fieldType{
		Kind: "value", Nullable: nullable,
		Unnamed:   ruleInside(s, schemas, nil, boundKeyword),
		Unreached: ruleInside(s, schemas, nil, shapeKeyword),
	}
}

func parseObject(s schema, nullable bool, schemas map[string]schema) (fieldType, error) {
	var values schema
	if len(s.Properties) > 0 || len(s.AdditionalProperties) == 0 || json.Unmarshal(s.AdditionalProperties, &values) != nil {
		return valueOf(s, nullable, schemas), nil
	}

	item, err := parseFieldType(values, schemas)
	if err != nil {
		return fieldType{}, refusal.At(fmt.Errorf("reading additionalProperties: %w", err), "additionalProperties")
	}

	return fieldType{Kind: "map", Item: &item, Nullable: nullable, Unnamed: ruleInside(s, schemas, nil, boundKeyword)}, nil
}

const schemaPrefix = "#/components/schemas/"

func refName(ref string, schemas map[string]schema) (string, error) {
	if !strings.HasPrefix(ref, schemaPrefix) {
		return "", refusal.At(fmt.Errorf("resolving %q: only #/components/schemas refs are supported", ref), "$ref")
	}

	name := strings.TrimPrefix(ref, schemaPrefix)
	if _, ok := schemas[name]; !ok {
		return "", refusal.At(fmt.Errorf("resolving %q: no such schema", ref), "$ref")
	}

	return name, nil
}

func parseOperations(paths map[string]map[string]json.RawMessage, declared components, types []TypeDef) ([]Operation, error) {
	if len(paths) == 0 {
		return nil, refusal.At(fmt.Errorf("reading the OpenAPI paths: there are none, the paths are the surface of a REST API"), "paths")
	}

	byName := map[string]TypeDef{}
	for _, t := range types {
		byName[t.Name] = t
	}

	ops := []Operation{}
	owners := map[string]string{}
	mistakes := []error{}

	for _, path := range sortedKeys(paths) {
		item := paths[path]

		if _, refers := item["$ref"]; refers {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("reading the path %q: it holds $ref, write each operation below the path", path), "paths", path, "$ref"))
		}

		if _, shares := item["parameters"]; shares {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("reading the path %q: it holds parameters, write the parameters in each operation of the path", path), "paths", path, "parameters"))
		}

		for _, method := range methods {
			raw, ok := item[method]
			if !ok {
				continue
			}

			op, err := parseOperation(path, method, raw, declared, byName)
			if err != nil {
				mistakes = append(mistakes, refusal.At(fmt.Errorf("reading %s %s: %w", strings.ToUpper(method), path, err), op.place()...))

				continue
			}

			if earlier, taken := owners[op.Ident]; taken {
				both := fmt.Errorf("reading the operations: %q and %q both give the function %s", earlier, op.ID, op.Ident)
				mistakes = append(mistakes, refusal.At(both, append(op.place(), "operationId")...))
			}

			owners[op.Ident] = op.ID
			ops = append(ops, op)
		}
	}

	if err := errors.Join(mistakes...); err != nil {
		return nil, err
	}

	sort.SliceStable(ops, func(i, j int) bool {
		return ops[i].Path < ops[j].Path || ops[i].Path == ops[j].Path && ops[i].Method < ops[j].Method
	})

	return ops, nil
}

func parseOperation(path, method string, raw json.RawMessage, declared components, byName map[string]TypeDef) (Operation, error) {
	placed := Operation{MethodLower: method, Path: path}

	var op operation
	if err := configgen.DecodeKnownKeys(raw, &op); err != nil {
		return placed, err
	}

	if err := declared.resolve(&op); err != nil {
		return placed, err
	}

	if op.OperationID == "" {
		return placed, fmt.Errorf("operationId is required, layout.calls names the operation by it")
	}

	if err := checkName("operationId", op.OperationID); err != nil {
		return placed, refusal.At(err, "operationId")
	}

	if op.Auth != "" && op.Auth != AuthBearer {
		return placed, refusal.At(fmt.Errorf("x-auth is %q, the only value is %q", op.Auth, AuthBearer), "x-auth")
	}

	params, query, err := parseParams(path, op, declared.Schemas)
	if err != nil {
		return placed, err
	}

	body, err := parseBody(op, declared.Schemas)
	if err != nil {
		return placed, refusal.At(err, "requestBody")
	}

	if err := (reach{what: "the request body", withBounds: true, byName: byName}).check(body); err != nil {
		return placed, refusal.At(err, "requestBody")
	}

	response, status, stream, err := parseResponse(op, declared.Schemas)
	if err != nil {
		return placed, refusal.At(err, "responses")
	}

	if stream && method != "get" {
		return placed, refusal.At(fmt.Errorf("it answers %s, and only a GET operation answers a stream", eventStreamContent), "responses")
	}

	if stream && body != "" {
		return placed, refusal.At(fmt.Errorf("an operation that answers a stream takes no request body"), "requestBody")
	}

	return Operation{
		ID:            op.OperationID,
		Ident:         rustname.RustIdent(op.OperationID),
		Method:        strings.ToUpper(method),
		MethodLower:   method,
		Path:          path,
		Params:        params,
		Query:         query,
		Body:          body,
		Response:      response,
		Status:        status,
		InvalidStatus: invalidStatus(op),
		Auth:          op.Auth != "",
		Stream:        stream,
	}, nil
}

func (o Operation) place() []any { return []any{"paths", o.Path, o.MethodLower} }

func parseParams(path string, op operation, schemas map[string]schema) ([]Param, []QueryParam, error) {
	declared := map[string]Param{}
	query := []QueryParam{}
	seenQuery := map[string]bool{}

	for i, p := range op.Parameters {
		parsed, err := parseParam(p, schemas)
		if err != nil {
			return nil, nil, refusal.At(err, "parameters", i)
		}

		_, twice := declared[p.Name]
		if p.In == "path" && twice || p.In == "query" && seenQuery[p.Name] {
			return nil, nil, refusal.At(fmt.Errorf("%s parameter %q is declared twice", p.In, p.Name), "parameters", i)
		}

		if p.In == "path" {
			declared[p.Name] = parsed

			continue
		}

		seenQuery[p.Name] = true

		query = append(query, QueryParam{Name: p.Name, Ident: parsed.Ident, Kind: parsed.Kind, Required: p.Required, Bounds: parsed.Bounds})
	}

	params := []Param{}

	for _, match := range pathParamPattern.FindAllStringSubmatch(path, -1) {
		p, ok := declared[match[1]]
		if !ok {
			return nil, nil, fmt.Errorf("path parameter %q is not declared", match[1])
		}

		params = append(params, p)
	}

	for _, q := range query {
		if _, taken := declared[q.Name]; taken {
			return nil, nil, refusal.At(fmt.Errorf("%q is declared both in path and in query, one name is one argument", q.Name), "parameters")
		}
	}

	return params, query, nil
}

func parseParam(p parameter, schemas map[string]schema) (Param, error) {
	if p.In != "path" && p.In != "query" {
		return Param{}, refusal.At(fmt.Errorf("%s parameter %q is not generated, a parameter stands in path or in query", p.In, p.Name), "in")
	}

	kind, nullable, err := p.Schema.kind()
	if err != nil {
		return Param{}, refusal.At(fmt.Errorf("%s parameter %q: %w", p.In, p.Name, err), "schema")
	}

	if kind != "string" && kind != "integer" {
		return Param{}, refusal.At(fmt.Errorf("%s parameter %q must be a string or an integer, got %q", p.In, p.Name, kind), "schema", "type")
	}

	if nullable && p.In == "path" {
		return Param{}, refusal.At(fmt.Errorf("path parameter %q allows null, a url cannot carry null", p.Name), "schema")
	}

	if nullable && p.Required {
		return Param{}, refusal.At(fmt.Errorf("required query parameter %q allows null, a url cannot carry null, remove required and leave the parameter out instead", p.Name), "required")
	}

	bounds, err := parseBounds(p.Schema, fieldType{Kind: kind, Nullable: nullable})
	if err != nil {
		return Param{}, refusal.At(fmt.Errorf("%s parameter %q: %w", p.In, p.Name, err), "schema")
	}

	if keyword := ruleInside(choicesOf(p.Schema), schemas, nil, anyKeyword); keyword != "" {
		return Param{}, refusal.At(fmt.Errorf("%s parameter %q %s", p.In, p.Name, besideAType(keyword)), "schema")
	}

	return Param{Name: p.Name, Ident: rustname.Snake(p.Name), Kind: kind, Bounds: bounds}, refusal.At(checkName(p.In+" parameter", p.Name), "name")
}

func parseBody(op operation, schemas map[string]schema) (string, error) {
	if len(op.RequestBody.Content) == 0 {
		return "", nil
	}

	return schemaOfContent("the request body", op.RequestBody.Content, jsonContent, schemas)
}

func parseResponse(op operation, schemas map[string]schema) (string, int, bool, error) {
	codes := sortedKeys(op.Responses)

	for _, code := range codes {
		if headers := sortedKeys(op.Responses[code].Headers); len(headers) > 0 {
			return "", 0, false, refusal.At(fmt.Errorf("the %s response declares the header %q, the engine generates no response header", code, headers[0]), code, "headers", headers[0])
		}
	}

	for _, code := range codes {
		status, err := strconv.Atoi(code)
		if err != nil || status < 200 || status > 299 {
			continue
		}

		held := op.Responses[code].Content
		if len(held) == 0 {
			return "", status, false, nil
		}

		contentType := jsonContent
		_, stream := held[eventStreamContent]

		if stream {
			contentType = eventStreamContent
		}

		name, err := schemaOfContent("the "+code+" response", held, contentType, schemas)
		if err != nil {
			return "", 0, false, refusal.At(err, code)
		}

		return name, status, stream, nil
	}

	return "", 0, false, fmt.Errorf("a 2xx response is required")
}

func schemaOfContent(what string, held map[string]content, contentType string, schemas map[string]schema) (string, error) {
	if _, known := held[contentType]; !known || len(held) > 1 {
		return "", refusal.At(fmt.Errorf("%s has the content %s, the engine writes one content, %s or the %s of a response", what, strings.Join(sortedKeys(held), " and "), jsonContent, eventStreamContent), "content")
	}

	ref := held[contentType].Schema.Ref
	if ref == "" {
		return "", refusal.At(fmt.Errorf("%s must $ref a component schema", what), "content", contentType, "schema")
	}

	name, err := refName(ref, schemas)
	if err != nil {
		return "", refusal.At(fmt.Errorf("%s %w", what, err), "content", contentType, "schema")
	}

	return name, nil
}

func invalidStatus(op operation) int {
	for _, candidate := range []struct {
		code   string
		status int
	}{{"422", 422}, {"400", 400}} {
		if _, ok := op.Responses[candidate.code]; ok {
			return candidate.status
		}
	}

	return 400
}

func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}

func joinLastWithAnd(names []string) string {
	last := len(names) - 1
	if last == 0 {
		return names[0]
	}

	return strings.Join(names[:last], ", ") + " and " + names[last]
}

func rustLiteral(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, `\`, `\\`), `"`, `\"`)
}
