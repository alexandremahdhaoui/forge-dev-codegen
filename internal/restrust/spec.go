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
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type document struct {
	Paths      map[string]map[string]json.RawMessage `json:"paths"`
	Components components                            `json:"components"`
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
		return fmt.Errorf("reading a schema type: %w", err)
	}

	*t = many

	return nil
}

func (s schema) kind() (string, bool, error) {
	named := slices.DeleteFunc(slices.Clone(s.Types), func(name string) bool { return name == "null" })
	if len(named) > 1 {
		return "", false, fmt.Errorf("type lists %s, a property holds one type and null", joinLastWithAnd(named))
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
	Kind     string
	Ref      string
	Item     *fieldType
	Nullable bool
	Bounds   Bounds
	Unnamed  string
}

type TypeDef struct {
	Name   string
	Fields []Field

	Unnamed string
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

	var parsed document
	if err := yaml.Unmarshal(doc, &parsed); err != nil {
		return nil, fmt.Errorf("parsing the OpenAPI document: %w", err)
	}

	types, err := parseTypes(parsed.Components.Schemas)
	if err != nil {
		return nil, err
	}

	operations, err := parseOperations(parsed, types)
	if err != nil {
		return nil, err
	}

	return &Spec{Types: types, Operations: operations}, nil
}

func refuseKeysOfControllers(value any, place []string) error {
	switch held := value.(type) {
	case map[string]any:
		for _, key := range sortedKeys(held) {
			if slices.Contains(keysOfControllers, key) {
				return fmt.Errorf("reading %s: the API document holds %s, stores, ports, controllers and streams stand in %s, and layout.calls names the method of an operation", strings.Join(place, "."), key, controllers.File)
			}

			if err := refuseKeysOfControllers(held[key], append(slices.Clone(place), key)); err != nil {
				return err
			}
		}
	case []any:
		for at, item := range held {
			if err := refuseKeysOfControllers(item, append(slices.Clone(place), fmt.Sprint(at))); err != nil {
				return err
			}
		}
	}

	return nil
}

func parseTypes(schemas map[string]schema) ([]TypeDef, error) {
	types := make([]TypeDef, 0, len(schemas))

	for _, name := range sortedKeys(schemas) {
		if name == forgeDevSpecSchema {
			continue
		}

		if err := checkName("schema", name); err != nil {
			return nil, err
		}

		s := schemas[name]

		if s.Ref != "" {
			return nil, fmt.Errorf("reading schema %q: it only refers to %q, name that schema where %q is used", name, s.Ref, name)
		}

		kind, nullable, err := s.kind()
		if err != nil {
			return nil, fmt.Errorf("reading schema %q: %w", name, err)
		}

		if kind != "object" && kind != "" {
			return nil, fmt.Errorf("reading schema %q: only object schemas become types, got %q", name, kind)
		}

		if nullable {
			return nil, fmt.Errorf("reading schema %q: a type is never null, allow null on the property that uses the type", name)
		}

		fields, err := parseFields(name, s, schemas)
		if err != nil {
			return nil, err
		}

		beyondProperties := choicesOf(s)
		beyondProperties.AdditionalProperties = s.AdditionalProperties

		types = append(types, TypeDef{
			Name:    name,
			Fields:  fields,
			Unnamed: unnamedBound(beyondProperties, schemas, nil),
		})
	}

	return types, nil
}

func parseFields(typeName string, s schema, schemas map[string]schema) ([]Field, error) {
	fields := make([]Field, 0, len(s.Properties))

	for _, name := range sortedKeys(s.Properties) {
		if err := checkName("property", name); err != nil {
			return nil, fmt.Errorf("reading schema %q: %w", typeName, err)
		}

		ft, err := parseFieldType(s.Properties[name], schemas)
		if err != nil {
			return nil, fmt.Errorf("reading property %q of schema %q: %w", name, typeName, err)
		}

		fields = append(fields, Field{
			Name:     name,
			Ident:    rustname.RustIdent(name),
			Optional: !slices.Contains(s.Required, name),
			Type:     ft,
		})
	}

	return fields, nil
}

func parseBounds(s schema, ft fieldType) (Bounds, error) {
	enum, err := parseEnum(s, ft)
	if err != nil {
		return Bounds{}, err
	}

	bounds := Bounds{Enum: enum, MinLength: s.MinLength, MaxLength: s.MaxLength}

	if err := checkLengths(s, ft); err != nil {
		return Bounds{}, err
	}

	if s.Pattern == nil {
		return bounds, nil
	}

	if ft.Kind != "string" {
		return Bounds{}, fmt.Errorf("pattern is declared on a property of type %s, a pattern bounds a string property only", ft.Kind)
	}

	bounds.Pattern, err = parsePattern(*s.Pattern)

	return bounds, err
}

func parseEnum(s schema, ft fieldType) ([]string, error) {
	if s.Enum != nil && ft.Kind != "string" {
		return nil, fmt.Errorf("enum is declared on a property of type %s, the engine checks an enum on a string property only", ft.Kind)
	}

	enum := make([]string, 0, len(s.Enum))
	listsNull := false

	for _, raw := range s.Enum {
		var decoded any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return nil, fmt.Errorf("reading enum value %s: %w", raw, err)
		}

		if decoded == nil && ft.Nullable {
			listsNull = true

			continue
		}

		value, isString := decoded.(string)
		if !isString {
			return nil, fmt.Errorf("enum value %s is not a string, every enum value of a string property is a string", raw)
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
			return fmt.Errorf("%s is declared on a property of type %s, a length bounds a string property only", bound.keyword, ft.Kind)
		}

		if *bound.value < 0 {
			return fmt.Errorf("%s is %d, a length counts characters and is never below zero", bound.keyword, *bound.value)
		}
	}

	if s.MinLength != nil && s.MaxLength != nil && *s.MinLength > *s.MaxLength {
		return fmt.Errorf("minLength %d is above maxLength %d, no value fits", *s.MinLength, *s.MaxLength)
	}

	return nil
}

func parseFieldType(s schema, schemas map[string]schema) (fieldType, error) {
	ft, err := parseShape(s, schemas)
	if err != nil {
		return fieldType{}, err
	}

	if ft.Kind != "value" && ft.Kind != "map" {
		ft.Unnamed = unnamedBound(choicesOf(s), schemas, nil)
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
			return fieldType{}, err
		}

		return fieldType{Kind: "array", Item: &item, Nullable: nullable}, nil
	case "object":
		return parseObject(s, nullable, schemas)
	default:
		return fieldType{Kind: "value", Nullable: nullable, Unnamed: unnamedBound(s, schemas, nil)}, nil
	}
}

func parseObject(s schema, nullable bool, schemas map[string]schema) (fieldType, error) {
	unnamed := unnamedBound(s, schemas, nil)

	var values schema
	if len(s.Properties) > 0 || len(s.AdditionalProperties) == 0 || json.Unmarshal(s.AdditionalProperties, &values) != nil {
		return fieldType{Kind: "value", Nullable: nullable, Unnamed: unnamed}, nil
	}

	item, err := parseFieldType(values, schemas)
	if err != nil {
		return fieldType{}, fmt.Errorf("reading additionalProperties: %w", err)
	}

	return fieldType{Kind: "map", Item: &item, Nullable: nullable, Unnamed: unnamed}, nil
}

const schemaPrefix = "#/components/schemas/"

func refName(ref string, schemas map[string]schema) (string, error) {
	if !strings.HasPrefix(ref, schemaPrefix) {
		return "", fmt.Errorf("resolving %q: only #/components/schemas refs are supported", ref)
	}

	name := strings.TrimPrefix(ref, schemaPrefix)
	if _, ok := schemas[name]; !ok {
		return "", fmt.Errorf("resolving %q: no such schema", ref)
	}

	return name, nil
}

func parseOperations(doc document, types []TypeDef) ([]Operation, error) {
	if len(doc.Paths) == 0 {
		return nil, fmt.Errorf("reading the OpenAPI paths: there are none, the paths are the surface of a REST API")
	}

	byName := map[string]TypeDef{}
	for _, t := range types {
		byName[t.Name] = t
	}

	ops := []Operation{}
	owners := map[string]string{}

	for _, path := range sortedKeys(doc.Paths) {
		item := doc.Paths[path]

		if _, refers := item["$ref"]; refers {
			return nil, fmt.Errorf("reading the path %q: it holds $ref, write each operation below the path", path)
		}

		if _, shares := item["parameters"]; shares {
			return nil, fmt.Errorf("reading the path %q: it holds parameters, write the parameters in each operation of the path", path)
		}

		for _, method := range methods {
			raw, ok := item[method]
			if !ok {
				continue
			}

			op, err := parseOperation(path, method, raw, doc.Components, byName)
			if err != nil {
				return nil, err
			}

			if earlier, taken := owners[op.Ident]; taken {
				return nil, fmt.Errorf("reading the operations: %q and %q both give the function %s", earlier, op.ID, op.Ident)
			}

			owners[op.Ident] = op.ID
			ops = append(ops, op)
		}
	}

	sort.SliceStable(ops, func(i, j int) bool {
		return ops[i].Path < ops[j].Path || ops[i].Path == ops[j].Path && ops[i].Method < ops[j].Method
	})

	return ops, nil
}

func parseOperation(path, method string, raw json.RawMessage, declared components, byName map[string]TypeDef) (Operation, error) {
	where := fmt.Sprintf("%s %s", strings.ToUpper(method), path)

	var op operation
	if err := json.Unmarshal(raw, &op); err != nil {
		return Operation{}, fmt.Errorf("reading %s: %w", where, err)
	}

	if err := declared.resolve(&op); err != nil {
		return Operation{}, fmt.Errorf("reading %s: %w", where, err)
	}

	if op.OperationID == "" {
		return Operation{}, fmt.Errorf("reading %s: operationId is required, layout.calls names the operation by it", where)
	}

	if err := checkName("operationId", op.OperationID); err != nil {
		return Operation{}, fmt.Errorf("reading %s: %w", where, err)
	}

	if op.Auth != "" && op.Auth != AuthBearer {
		return Operation{}, fmt.Errorf("reading %s: x-auth is %q, the only value is %q", where, op.Auth, AuthBearer)
	}

	params, query, err := parseParams(where, path, op, declared.Schemas)
	if err != nil {
		return Operation{}, err
	}

	body, err := parseBody(where, op, declared.Schemas)
	if err != nil {
		return Operation{}, err
	}

	if err := checkBoundsAreReached(where, body, byName); err != nil {
		return Operation{}, err
	}

	response, status, stream, err := parseResponse(where, op, declared.Schemas)
	if err != nil {
		return Operation{}, err
	}

	if stream && method != "get" {
		return Operation{}, fmt.Errorf("reading %s: it answers %s, and only a GET operation answers a stream", where, eventStreamContent)
	}

	if stream && body != "" {
		return Operation{}, fmt.Errorf("reading %s: an operation that answers a stream takes no request body", where)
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

func parseParams(where, path string, op operation, schemas map[string]schema) ([]Param, []QueryParam, error) {
	declared := map[string]Param{}
	query := []QueryParam{}
	seenQuery := map[string]bool{}

	for _, p := range op.Parameters {
		if p.In != "path" && p.In != "query" {
			return nil, nil, fmt.Errorf("reading %s: %s parameter %q is not generated, a parameter stands in path or in query", where, p.In, p.Name)
		}

		kind, nullable, err := p.Schema.kind()
		if err != nil {
			return nil, nil, fmt.Errorf("reading %s: %s parameter %q: %w", where, p.In, p.Name, err)
		}

		if kind != "string" && kind != "integer" {
			return nil, nil, fmt.Errorf("reading %s: %s parameter %q must be a string or an integer, got %q", where, p.In, p.Name, kind)
		}

		if nullable && p.In == "path" {
			return nil, nil, fmt.Errorf("reading %s: path parameter %q allows null, a url cannot carry null", where, p.Name)
		}

		if nullable && p.Required {
			return nil, nil, fmt.Errorf("reading %s: required query parameter %q allows null, a url cannot carry null, remove required and leave the parameter out instead", where, p.Name)
		}

		bounds, err := parseBounds(p.Schema, fieldType{Kind: kind, Nullable: nullable})
		if err != nil {
			return nil, nil, fmt.Errorf("reading %s: %s parameter %q: %w", where, p.In, p.Name, err)
		}

		if keyword := unnamedBound(choicesOf(p.Schema), schemas, nil); keyword != "" {
			return nil, nil, fmt.Errorf("reading %s: %s parameter %q %s", where, p.In, p.Name, besideAType(keyword))
		}

		if err := checkName(p.In+" parameter", p.Name); err != nil {
			return nil, nil, fmt.Errorf("reading %s: %w", where, err)
		}

		if p.In == "path" {
			if _, twice := declared[p.Name]; twice {
				return nil, nil, fmt.Errorf("reading %s: path parameter %q is declared twice", where, p.Name)
			}

			declared[p.Name] = Param{Name: p.Name, Ident: rustname.Snake(p.Name), Kind: kind, Bounds: bounds}

			continue
		}

		if seenQuery[p.Name] {
			return nil, nil, fmt.Errorf("reading %s: query parameter %q is declared twice", where, p.Name)
		}

		seenQuery[p.Name] = true

		query = append(query, QueryParam{
			Name:     p.Name,
			Ident:    rustname.Snake(p.Name),
			Kind:     kind,
			Required: p.Required,
			Bounds:   bounds,
		})
	}

	params := []Param{}

	for _, match := range pathParamPattern.FindAllStringSubmatch(path, -1) {
		p, ok := declared[match[1]]
		if !ok {
			return nil, nil, fmt.Errorf("reading %s: path parameter %q is not declared", where, match[1])
		}

		params = append(params, p)
	}

	for _, q := range query {
		if _, taken := declared[q.Name]; taken {
			return nil, nil, fmt.Errorf("reading %s: %q is declared both in path and in query, one name is one argument", where, q.Name)
		}
	}

	return params, query, nil
}

func parseBody(where string, op operation, schemas map[string]schema) (string, error) {
	if len(op.RequestBody.Content) == 0 {
		return "", nil
	}

	name, err := schemaOfContent(op.RequestBody.Content, jsonContent, schemas)
	if err != nil {
		return "", fmt.Errorf("reading %s: the request body %w", where, err)
	}

	return name, nil
}

func parseResponse(where string, op operation, schemas map[string]schema) (string, int, bool, error) {
	codes := sortedKeys(op.Responses)

	for _, code := range codes {
		if headers := sortedKeys(op.Responses[code].Headers); len(headers) > 0 {
			return "", 0, false, fmt.Errorf("reading %s: the %s response declares the header %q, the engine generates no response header", where, code, headers[0])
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

		name, err := schemaOfContent(held, contentType, schemas)
		if err != nil {
			return "", 0, false, fmt.Errorf("reading %s: the %s response %w", where, code, err)
		}

		return name, status, stream, nil
	}

	return "", 0, false, fmt.Errorf("reading %s: a 2xx response is required", where)
}

func schemaOfContent(held map[string]content, contentType string, schemas map[string]schema) (string, error) {
	if _, known := held[contentType]; !known || len(held) > 1 {
		return "", fmt.Errorf("has the content %s, the engine writes one content, %s or the %s of a response", strings.Join(sortedKeys(held), " and "), jsonContent, eventStreamContent)
	}

	ref := held[contentType].Schema.Ref
	if ref == "" {
		return "", fmt.Errorf("must $ref a component schema")
	}

	return refName(ref, schemas)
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
