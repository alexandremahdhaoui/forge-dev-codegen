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
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/rustname"
)

type document struct {
	Paths      map[string]map[string]json.RawMessage `json:"paths"`
	Components struct {
		Schemas map[string]schema `json:"schemas"`
	} `json:"components"`
}

type schema struct {
	Type       typeName          `json:"type"`
	Ref        string            `json:"$ref"`
	Store      json.RawMessage   `json:"x-store"`
	Required   []string          `json:"required"`
	Properties map[string]schema `json:"properties"`
	Items      *schema           `json:"items"`
	Enum       []json.RawMessage `json:"enum"`
	MinLength  *int              `json:"minLength"`
	MaxLength  *int              `json:"maxLength"`
	Format     string            `json:"format"`
}

type typeName string

func (t *typeName) UnmarshalJSON(raw []byte) error {
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		*t = typeName(single)

		return nil
	}

	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return fmt.Errorf("reading a schema type: %w", err)
	}

	for _, name := range many {
		if name != "null" {
			*t = typeName(name)

			return nil
		}
	}

	return nil
}

type content struct {
	Schema schema `json:"schema"`
}

type portRef struct {
	Declared bool
	Kind     string
	Name     string
	Methods  []portMethod
	Instant  string
	Span     string
	Subject  string
	Value    string
	Jwks     *jwksBlock
	Adapters *[]string
}

type jwksBlock struct {
	URL     string   `json:"url"`
	Issuers []string `json:"issuers"`
}

type portMethod struct {
	Name    string `json:"name"`
	Request string `json:"request"`
	Reply   string `json:"reply"`
}

func (p *portRef) UnmarshalJSON(raw []byte) error {
	var name string
	if err := json.Unmarshal(raw, &name); err == nil {
		p.Name = name

		return nil
	}

	var declared struct {
		Kind     string       `json:"kind"`
		Name     string       `json:"name"`
		Methods  []portMethod `json:"methods"`
		Instant  string       `json:"instant"`
		Span     string       `json:"span"`
		Subject  string       `json:"subject"`
		Value    string       `json:"value"`
		Jwks     *jwksBlock   `json:"jwks"`
		Adapters *[]string    `json:"adapters"`
	}

	if err := json.Unmarshal(raw, &declared); err != nil {
		return fmt.Errorf("reading an x-ports entry: an entry is either a port name or an object naming kind, name and what that kind needs: %w", err)
	}

	p.Declared = true
	p.Kind = declared.Kind
	p.Name = declared.Name
	p.Methods = declared.Methods
	p.Instant = declared.Instant
	p.Span = declared.Span
	p.Subject = declared.Subject
	p.Value = declared.Value
	p.Jwks = declared.Jwks
	p.Adapters = declared.Adapters

	return nil
}

type operation struct {
	OperationID string          `json:"operationId"`
	Summary     string          `json:"summary"`
	Controller  string          `json:"x-controller"`
	Ports       []portRef       `json:"x-ports"`
	Auth        string          `json:"x-auth"`
	Stream      json.RawMessage `json:"x-stream"`
	Parameters  []struct {
		Name     string `json:"name"`
		In       string `json:"in"`
		Required bool   `json:"required"`
		Schema   schema `json:"schema"`
	} `json:"parameters"`
	RequestBody struct {
		Content map[string]content `json:"content"`
	} `json:"requestBody"`
	Responses map[string]struct {
		Content map[string]content `json:"content"`
	} `json:"responses"`
}

type Field struct {
	Name      string
	Ident     string
	Renamed   bool
	Optional  bool
	Type      fieldType
	Enum      []string
	MinLength *int
	MaxLength *int
	Format    string
}

type fieldType struct {
	Kind string
	Ref  string
	Item *fieldType
}

type TypeDef struct {
	Name   string
	Snake  string
	Store  *Store
	Fields []Field
}

type Store struct {
	Key      string
	KeyIdent string
	Lookups  []Lookup
	Adapters []string
	Order    *Field
}

type Lookup struct {
	By      []string
	Idents  []string
	Answers string
}

type Param struct {
	Name  string
	Ident string
	Kind  string
}

type QueryParam struct {
	Name     string
	Ident    string
	Kind     string
	Required bool
}

type HandMethod struct {
	Name   string
	Ident  string
	Params []HandParam
	Reply  string
}

type HandParam struct {
	Ident  string
	Type   string
	Schema bool
}

type HandPort struct {
	Name          string
	Snake         string
	Kind          string
	Instant       string
	InstantField  string
	Span          string
	SpanField     string
	Subject       string
	SubjectFields []Field
	Value         string
	ValueField    string
	JwksURL       string
	JwksIssuers   []string
	Adapters      []string
	Methods       []HandMethod
}

type Operation struct {
	ID             string
	Ident          string
	Summary        string
	Method         string
	MethodLower    string
	Path           string
	Params         []Param
	Query          []QueryParam
	Body           string
	Response       string
	Status         int
	InvalidStatus  int
	Controller     string
	Ports          []string
	Auth           bool
	Stream         bool
	StreamFrom     string
	StreamKey      string
	StreamAdapters []string
}

type Controller struct {
	Name       string
	Snake      string
	Pascal     string
	Ports      []string
	Operations []Operation
}

type Spec struct {
	Types       []TypeDef
	Stores      []TypeDef
	Events      []Event
	HandPorts   []HandPort
	Controllers []Controller
	Operations  []Operation
	Auth        bool
}

type Event struct {
	TypeDef

	From     TypeDef
	KeyIdent string
	Adapters []string
}

var methods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

const forgeDevSpecSchema = "Spec"

const AuthBearer = "bearer"

const FeedAdapterMemory = "memory"

func FeedAdapterKinds() []string {
	return []string{FeedAdapterMemory}
}

const StorePortSuffix = "Store"

const SubscribePortSuffix = "Subscribe"

const (
	ClockPortKind    = "clock"
	StringPortKind   = "string"
	VerifierPortKind = "verifier"
)

const (
	ClockAdapterMemory = "memory"
	ClockAdapterSystem = "system"
)

const StringAdapterSetting = "setting"

const (
	VerifierAdapterJwks   = "jwks"
	VerifierAdapterSecret = "secret"
)

func PortKinds() []string {
	return []string{ClockPortKind, StringPortKind, VerifierPortKind}
}

func ClockAdapterKinds() []string {
	return []string{ClockAdapterMemory, ClockAdapterSystem}
}

func StringAdapterKinds() []string {
	return []string{StringAdapterSetting}
}

func VerifierAdapterKinds() []string {
	return []string{VerifierAdapterJwks, VerifierAdapterSecret}
}

const (
	LookupOne  = "one"
	LookupPage = "page"
)

const (
	StoreAdapterSqlite = "sqlite"
	StoreAdapterMemory = "memory"
)

func LookupWords() []string {
	return []string{LookupOne, LookupPage}
}

func StoreAdapterKinds() []string {
	return []string{StoreAdapterMemory, StoreAdapterSqlite}
}

const eventStreamContent = "text/event-stream"

const jsonContent = "application/json"

func checkName(what, name string) error {
	if rustname.IsSnakeIdent(rustname.Snake(name)) {
		return nil
	}

	return fmt.Errorf("reading %s %q: its snake form %q is not a name Rust or SQL can spell, use letters, digits and underscores and start with a letter", what, name, rustname.Snake(name))
}

var pathParamPattern = regexp.MustCompile(`\{([^}]+)\}`)

func Parse(doc []byte) (*Spec, error) {
	var parsed document
	if err := yaml.Unmarshal(doc, &parsed); err != nil {
		return nil, fmt.Errorf("parsing the OpenAPI document: %w", err)
	}

	types, err := parseTypes(parsed.Components.Schemas)
	if err != nil {
		return nil, err
	}

	stores := []TypeDef{}
	for _, t := range types {
		if t.Store != nil {
			stores = append(stores, t)
		}
	}

	operations, hands, err := parseOperations(parsed.Paths, types, stores)
	if err != nil {
		return nil, err
	}

	events, err := eventTypes(operations, types)
	if err != nil {
		return nil, err
	}

	auth := false

	for _, op := range operations {
		auth = auth || op.Auth
	}

	return &Spec{
		Types:       types,
		Stores:      stores,
		Events:      events,
		HandPorts:   hands,
		Controllers: groupControllers(operations),
		Operations:  operations,
		Auth:        auth,
	}, nil
}

func eventTypes(operations []Operation, types []TypeDef) ([]Event, error) {
	byName := map[string]TypeDef{}
	for _, t := range types {
		byName[t.Name] = t
	}

	streamed := map[string]Operation{}

	for _, op := range operations {
		if !op.Stream {
			continue
		}

		known, seen := streamed[op.Response]
		if seen && known.StreamFrom != op.StreamFrom {
			return nil, fmt.Errorf("reading the x-stream operations: %q and %q both carry %q and read it from %q and %q, one event has one source", known.ID, op.ID, op.Response, known.StreamFrom, op.StreamFrom)
		}

		if seen && known.StreamKey != op.StreamKey {
			return nil, fmt.Errorf("reading the x-stream operations: %q and %q both carry %q and publish it under %q and %q, one event has one key", known.ID, op.ID, op.Response, known.StreamKey, op.StreamKey)
		}

		streamed[op.Response] = op
	}

	events := []Event{}

	for _, t := range types {
		op, ok := streamed[t.Name]
		if !ok {
			continue
		}

		events = append(events, Event{
			TypeDef:  t,
			From:     byName[op.StreamFrom],
			KeyIdent: rustname.RustIdent(op.StreamKey),
			Adapters: op.StreamAdapters,
		})
	}

	return events, nil
}

func parseTypes(schemas map[string]schema) ([]TypeDef, error) {
	names := sortedKeys(schemas)
	types := make([]TypeDef, 0, len(names))

	for _, name := range names {
		if name == forgeDevSpecSchema {
			continue
		}

		if err := checkName("schema", name); err != nil {
			return nil, err
		}

		s := schemas[name]

		if s.Type != "object" && s.Type != "" {
			return nil, fmt.Errorf("reading schema %q: only object schemas become types, got %q", name, s.Type)
		}

		fields, err := parseFields(name, s, schemas)
		if err != nil {
			return nil, err
		}

		store, err := parseStore(name, s.Store, fields)
		if err != nil {
			return nil, err
		}

		types = append(types, TypeDef{Name: name, Snake: rustname.Snake(name), Store: store, Fields: fields})
	}

	return types, nil
}

func parseStore(name string, raw json.RawMessage, fields []Field) (*Store, error) {
	if len(raw) == 0 {
		return nil, nil
	}

	var flag bool
	if err := json.Unmarshal(raw, &flag); err == nil {
		return nil, fmt.Errorf("reading schema %q: x-store is a boolean, it is an object naming %s", name, joinLastWithAnd(storeKeys))
	}

	var declared struct {
		Key     string `json:"key"`
		Lookups *[]struct {
			By      json.RawMessage `json:"by"`
			Answers string          `json:"answers"`
		} `json:"lookups"`
		Order    *string   `json:"order"`
		Adapters *[]string `json:"adapters"`
	}

	if err := json.Unmarshal(raw, &declared); err != nil {
		return nil, fmt.Errorf("reading schema %q: x-store is an object naming %s: %w", name, joinLastWithAnd(storeKeys), err)
	}

	if err := refuseUnknownStoreKeys(name, raw); err != nil {
		return nil, err
	}

	if declared.Key == "" {
		return nil, fmt.Errorf("reading schema %q: x-store names no key, key names the required string property every row is stored under", name)
	}

	if declared.Lookups == nil {
		return nil, fmt.Errorf("reading schema %q: x-store names no lookups, write an empty list when the key is the only way in", name)
	}

	if declared.Adapters == nil {
		return nil, fmt.Errorf("reading schema %q: x-store names no adapters, adapters lists which of %s the engine emits", name, list(StoreAdapterKinds()))
	}

	if err := checkStoreField(name, "x-store key", declared.Key, fields); err != nil {
		return nil, err
	}

	store := &Store{Key: declared.Key, KeyIdent: rustname.RustIdent(declared.Key)}

	seen := map[string]bool{}

	for _, entry := range *declared.Lookups {
		by, err := parseLookupBy(name, entry.By)
		if err != nil {
			return nil, err
		}

		held := map[string]bool{}
		idents := make([]string, 0, len(by))

		for _, field := range by {
			if err := checkStoreField(name, "x-store lookup", field, fields); err != nil {
				return nil, err
			}

			if field == declared.Key {
				return nil, fmt.Errorf("reading schema %q: x-store declares a lookup by %q, which is the key and is always reachable", name, field)
			}

			if held[field] {
				return nil, fmt.Errorf("reading schema %q: x-store declares a lookup naming %q twice in one by list, a lookup reads each property once", name, field)
			}

			held[field] = true

			idents = append(idents, rustname.RustIdent(field))
		}

		set := fieldSet(by)
		if seen[set] {
			return nil, fmt.Errorf("reading schema %q: x-store declares a lookup by %s twice", name, quoted(by))
		}

		seen[set] = true

		if entry.Answers != LookupOne && entry.Answers != LookupPage {
			return nil, fmt.Errorf("reading schema %q: the lookup by %s answers %q, a lookup answers one of %s", name, quoted(by), entry.Answers, list(LookupWords()))
		}

		if len(by) == 0 && entry.Answers == LookupOne {
			return nil, fmt.Errorf("reading schema %q: x-store declares a lookup by no property answering one, a lookup by no property reads every row and answers page", name)
		}

		store.Lookups = append(store.Lookups, Lookup{
			By:      by,
			Idents:  idents,
			Answers: entry.Answers,
		})
	}

	if len(*declared.Adapters) == 0 {
		return nil, fmt.Errorf("reading schema %q: x-store names an empty adapters list, a store nobody can build is a store nobody can use", name)
	}

	for _, kind := range *declared.Adapters {
		if kind != StoreAdapterSqlite && kind != StoreAdapterMemory {
			return nil, fmt.Errorf("reading schema %q: x-store names adapter kind %q, a store adapter is one of %s", name, kind, list(StoreAdapterKinds()))
		}

		store.Adapters = append(store.Adapters, kind)
	}

	if declared.Order == nil {
		return store, nil
	}

	order, err := parseOrder(name, *declared.Order, store, fields)
	if err != nil {
		return nil, err
	}

	store.Order = order

	return store, nil
}

var (
	storeKeys  = []string{"key", "lookups", "order", "adapters"}
	lookupKeys = []string{"by", "answers"}
)

func refuseUnknownStoreKeys(name string, raw json.RawMessage) error {
	var keys map[string]json.RawMessage

	if err := json.Unmarshal(raw, &keys); err != nil {
		return fmt.Errorf("reading schema %q: x-store is an object naming %s: %w", name, joinLastWithAnd(storeKeys), err)
	}

	for _, key := range sortedKeys(keys) {
		if !slices.Contains(storeKeys, key) {
			return fmt.Errorf("reading schema %q: x-store names %q, x-store names only %s", name, key, joinLastWithAnd(storeKeys))
		}
	}

	var entries struct {
		Lookups []map[string]json.RawMessage `json:"lookups"`
	}

	if err := json.Unmarshal(raw, &entries); err != nil {
		return fmt.Errorf("reading schema %q: x-store is an object naming %s: %w", name, joinLastWithAnd(storeKeys), err)
	}

	for _, entry := range entries.Lookups {
		for _, key := range sortedKeys(entry) {
			if !slices.Contains(lookupKeys, key) {
				return fmt.Errorf("reading schema %q: the lookup names %q, a lookup names only %s", name, key, joinLastWithAnd(lookupKeys))
			}
		}
	}

	return nil
}

func parseOrder(name, order string, store *Store, fields []Field) (*Field, error) {
	if err := checkStoreField(name, "x-store order", order, fields); err != nil {
		return nil, err
	}

	if order == store.Key {
		return nil, fmt.Errorf("reading schema %q: x-store orders by %q, which is the key, and a store with no order already reads every page in key order", name, order)
	}

	pages := 0

	for _, l := range store.Lookups {
		if l.Answers != LookupPage {
			continue
		}

		pages++

		if slices.Contains(l.By, order) {
			return nil, fmt.Errorf("reading schema %q: the page lookup by %s orders by %q, every row it answers holds one value there and only the key would order them", name, quoted(l.By), order)
		}
	}

	if pages == 0 {
		return nil, fmt.Errorf("reading schema %q: x-store names an order and holds no page lookup, an order no lookup reads is a declaration nobody honours", name)
	}

	return fieldNamed(fields, order), nil
}

func fieldNamed(fields []Field, name string) *Field {
	for i := range fields {
		if fields[i].Name == name {
			return &fields[i]
		}
	}

	return nil
}

func parseLookupBy(name string, raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, fmt.Errorf("reading schema %q: x-store declares a lookup naming no by, by is a list of the properties the lookup reads", name)
	}

	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		return nil, fmt.Errorf("reading schema %q: x-store declares a lookup by %q as a string, by is a list, write [%s]", name, single, single)
	}

	var items []*string
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("reading schema %q: x-store declares a lookup whose by is not a list of properties: %w", name, err)
	}

	by := make([]string, 0, len(items))

	for position, item := range items {
		if item == nil {
			return nil, fmt.Errorf("reading schema %q: reading item %d of the x-store lookup by list: the item is null, a list carries values and by names properties", name, position)
		}

		by = append(by, *item)
	}

	return by, nil
}

func fieldSet(by []string) string {
	sorted := append([]string(nil), by...)
	sort.Strings(sorted)

	return strings.Join(sorted, "\x00")
}

func quoted(by []string) string {
	if len(by) == 0 {
		return "no property"
	}

	parts := make([]string, 0, len(by))

	for _, field := range by {
		parts = append(parts, strconv.Quote(field))
	}

	return strings.Join(parts, ", ")
}

func checkStoreField(name, what, field string, fields []Field) error {
	for _, f := range fields {
		if f.Name != field {
			continue
		}

		if f.Optional || f.Type.Kind != "string" {
			return fmt.Errorf("reading schema %q: the %s names property %q, which must be a required string property", name, what, field)
		}

		return nil
	}

	return fmt.Errorf("reading schema %q: the %s names property %q, which the schema does not declare", name, what, field)
}

func list(values []string) string {
	return strings.Join(values, ", ")
}

func parseFields(typeName string, s schema, schemas map[string]schema) ([]Field, error) {
	required := map[string]bool{}
	for _, r := range s.Required {
		required[r] = true
	}

	names := sortedKeys(s.Properties)
	fields := make([]Field, 0, len(names))

	for _, name := range names {
		if err := checkName("property", name); err != nil {
			return nil, fmt.Errorf("reading schema %q: %w", typeName, err)
		}

		ft, err := parseFieldType(s.Properties[name], schemas)
		if err != nil {
			return nil, fmt.Errorf("reading property %q of schema %q: %w", name, typeName, err)
		}

		enum, err := parseBounds(s.Properties[name], ft)
		if err != nil {
			return nil, fmt.Errorf("reading property %q of schema %q: %w", name, typeName, err)
		}

		ident := rustname.RustIdent(name)

		fields = append(fields, Field{
			Name:      name,
			Ident:     ident,
			Renamed:   ident != name,
			Optional:  !required[name],
			Type:      ft,
			Enum:      enum,
			MinLength: s.Properties[name].MinLength,
			MaxLength: s.Properties[name].MaxLength,
			Format:    s.Properties[name].Format,
		})
	}

	return fields, nil
}

func parseBounds(s schema, ft fieldType) ([]string, error) {
	if s.Enum != nil && ft.Kind != "string" {
		return nil, fmt.Errorf("enum is declared on a property of type %s, the engine checks an enum on a string property only", ft.Kind)
	}

	if s.Enum != nil && len(s.Enum) == 0 {
		return nil, fmt.Errorf("enum is an empty list, an enum lists at least one value a request may carry")
	}

	enum := make([]string, 0, len(s.Enum))

	for _, raw := range s.Enum {
		var decoded any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return nil, fmt.Errorf("reading enum value %s: %w", raw, err)
		}

		value, isString := decoded.(string)
		if !isString {
			return nil, fmt.Errorf("enum value %s is not a string, every enum value of a string property is a string", raw)
		}

		enum = append(enum, value)
	}

	for _, bound := range []struct {
		keyword string
		value   *int
	}{{"minLength", s.MinLength}, {"maxLength", s.MaxLength}} {
		if bound.value == nil {
			continue
		}

		if ft.Kind != "string" {
			return nil, fmt.Errorf("%s is declared on a property of type %s, a length bounds a string property only", bound.keyword, ft.Kind)
		}

		if *bound.value < 0 {
			return nil, fmt.Errorf("%s is %d, a length counts characters and is never below zero", bound.keyword, *bound.value)
		}
	}

	if s.MinLength != nil && s.MaxLength != nil && *s.MinLength > *s.MaxLength {
		return nil, fmt.Errorf("minLength %d is above maxLength %d, no value fits", *s.MinLength, *s.MaxLength)
	}

	return enum, nil
}

func parseFieldType(s schema, schemas map[string]schema) (fieldType, error) {
	if s.Ref != "" {
		name, err := refName(s.Ref, schemas)
		if err != nil {
			return fieldType{}, err
		}

		return fieldType{Kind: "ref", Ref: name}, nil
	}

	switch s.Type {
	case "string", "integer", "number", "boolean":
		return fieldType{Kind: string(s.Type)}, nil
	case "array":
		if s.Items == nil {
			return fieldType{}, fmt.Errorf("an array needs items")
		}

		item, err := parseFieldType(*s.Items, schemas)
		if err != nil {
			return fieldType{}, err
		}

		return fieldType{Kind: "array", Item: &item}, nil
	default:
		return fieldType{Kind: "value"}, nil
	}
}

func refName(ref string, schemas map[string]schema) (string, error) {
	const prefix = "#/components/schemas/"

	if !strings.HasPrefix(ref, prefix) {
		return "", fmt.Errorf("resolving %q: only #/components/schemas refs are supported", ref)
	}

	name := strings.TrimPrefix(ref, prefix)
	if _, ok := schemas[name]; !ok {
		return "", fmt.Errorf("resolving %q: no such schema", ref)
	}

	return name, nil
}

func parseOperations(paths map[string]map[string]json.RawMessage, types, stores []TypeDef) ([]Operation, []HandPort, error) {
	if len(paths) == 0 && len(stores) == 0 {
		return nil, nil, fmt.Errorf("reading the OpenAPI paths: there are none and no schema declares x-store, a service's surface is its paths or its stores")
	}

	schemas := map[string]schema{}
	byName := map[string]TypeDef{}

	for _, t := range types {
		schemas[t.Name] = schema{}
		byName[t.Name] = t
	}

	storeNames := map[string]bool{}
	storeTypes := map[string]TypeDef{}

	for _, s := range stores {
		storeNames[s.Name+"Store"] = true
		storeTypes[s.Name] = s
	}

	hands, err := collectHandPorts(paths, byName, storeNames)
	if err != nil {
		return nil, nil, err
	}

	handNames := map[string]bool{}
	for _, h := range hands {
		handNames[h.Name] = true
	}

	ops := []Operation{}

	for path, item := range paths {
		for _, method := range methods {
			raw, ok := item[method]
			if !ok {
				continue
			}

			op, err := parseOperation(path, method, raw, schemas, byName, storeTypes, storeNames, handNames)
			if err != nil {
				return nil, nil, err
			}

			ops = append(ops, op)
		}
	}

	sort.Slice(ops, func(i, j int) bool {
		if ops[i].Path != ops[j].Path {
			return ops[i].Path < ops[j].Path
		}

		return ops[i].Method < ops[j].Method
	})

	return ops, hands, nil
}

func collectHandPorts(paths map[string]map[string]json.RawMessage, byName map[string]TypeDef, storeNames map[string]bool) ([]HandPort, error) {
	handsByName := map[string]HandPort{}

	for _, path := range sortedKeys(paths) {
		for _, method := range methods {
			raw, ok := paths[path][method]
			if !ok {
				continue
			}

			where := fmt.Sprintf("%s %s", strings.ToUpper(method), path)

			var op operation
			if err := json.Unmarshal(raw, &op); err != nil {
				return nil, fmt.Errorf("reading %s: %w", where, err)
			}

			for _, ref := range op.Ports {
				if !ref.Declared {
					continue
				}

				hand, err := parseHandPort(where, ref, byName, storeNames)
				if err != nil {
					return nil, err
				}

				known, seen := handsByName[hand.Name]
				if seen && !reflect.DeepEqual(known, hand) {
					return nil, fmt.Errorf("reading %s: x-ports declares port %q a second time with a different declaration, declare it once and name it by its name everywhere else", where, hand.Name)
				}

				handsByName[hand.Name] = hand
			}
		}
	}

	hands := make([]HandPort, 0, len(handsByName))
	for _, name := range sortedKeys(handsByName) {
		hands = append(hands, handsByName[name])
	}

	return hands, nil
}

func parseHandPort(where string, ref portRef, byName map[string]TypeDef, storeNames map[string]bool) (HandPort, error) {
	switch ref.Kind {
	case ClockPortKind:
		return parseClockPort(where, ref, byName, storeNames)
	case StringPortKind:
		return parseStringPort(where, ref, byName, storeNames)
	case VerifierPortKind:
		return parseVerifierPort(where, ref, byName, storeNames)
	default:
		return HandPort{}, fmt.Errorf("reading %s: x-ports declares a port of kind %q, the declared kinds are %s, every other entry is the name of a store or subscribe port", where, ref.Kind, list(PortKinds()))
	}
}

var portKindKeys = map[string][]string{
	ClockPortKind:    {"instant", "span"},
	StringPortKind:   {"value"},
	VerifierPortKind: {"subject", "jwks"},
}

func (p portRef) kindKeys() map[string]bool {
	return map[string]bool{
		"instant": p.Instant != "",
		"span":    p.Span != "",
		"subject": p.Subject != "",
		"value":   p.Value != "",
		"jwks":    p.Jwks != nil,
	}
}

func refuseAnotherKindsKey(where string, ref portRef) error {
	declared := ref.kindKeys()

	for _, kind := range PortKinds() {
		if kind == ref.Kind {
			continue
		}

		for _, key := range portKindKeys[kind] {
			if declared[key] {
				return fmt.Errorf("reading %s: %s port %q declares %s, which belongs to the %s kind, a %s port declares only %s", where, ref.Kind, ref.Name, key, kind, ref.Kind, list(portKindKeys[ref.Kind]))
			}
		}
	}

	return nil
}

func checkPortShape(where string, ref portRef, kinds []string, storeNames map[string]bool, writes string) error {
	if err := checkPortName(where, ref.Kind, ref.Name, storeNames); err != nil {
		return err
	}

	if err := refuseAnotherKindsKey(where, ref); err != nil {
		return err
	}

	if len(ref.Methods) > 0 {
		return fmt.Errorf("reading %s: %s port %q declares methods, a %s %s and the engine writes them", where, ref.Kind, ref.Name, ref.Kind, writes)
	}

	if ref.Adapters == nil {
		return fmt.Errorf("reading %s: %s port %q names no adapters, adapters lists which of %s the engine emits", where, ref.Kind, ref.Name, list(kinds))
	}

	if len(*ref.Adapters) == 0 {
		return fmt.Errorf("reading %s: %s port %q names an empty adapters list, a %s nobody can build is a %s nobody can use", where, ref.Kind, ref.Name, ref.Kind, ref.Kind)
	}

	for _, kind := range *ref.Adapters {
		if !holds(kinds, kind) {
			return fmt.Errorf("reading %s: %s port %q names adapter kind %q, a %s adapter is one of %s", where, ref.Kind, ref.Name, kind, ref.Kind, list(kinds))
		}
	}

	return nil
}

func parseClockPort(where string, ref portRef, byName map[string]TypeDef, storeNames map[string]bool) (HandPort, error) {
	if err := checkPortShape(where, ref, ClockAdapterKinds(), storeNames, "answers now and elapsed"); err != nil {
		return HandPort{}, err
	}

	instantField, err := oneFieldOf(where, ref, "instant", ref.Instant, clockFieldRule, byName)
	if err != nil {
		return HandPort{}, err
	}

	spanField, err := oneFieldOf(where, ref, "span", ref.Span, clockFieldRule, byName)
	if err != nil {
		return HandPort{}, err
	}

	if ref.Instant == ref.Span {
		return HandPort{}, fmt.Errorf("reading %s: clock port %q names %q as both its instant and its span, a moment and a duration are two schemas", where, ref.Name, ref.Instant)
	}

	return HandPort{
		Name:         ref.Name,
		Snake:        rustname.Snake(ref.Name),
		Kind:         ClockPortKind,
		Instant:      ref.Instant,
		InstantField: instantField,
		Span:         ref.Span,
		SpanField:    spanField,
		Adapters:     *ref.Adapters,
		Methods: []HandMethod{
			{Name: "now", Ident: "now", Reply: ref.Instant},
			{
				Name:   "elapsed",
				Ident:  "elapsed",
				Params: []HandParam{{Ident: "request", Type: ref.Instant, Schema: true}},
				Reply:  ref.Span,
			},
		},
	}, nil
}

func parseStringPort(where string, ref portRef, byName map[string]TypeDef, storeNames map[string]bool) (HandPort, error) {
	if err := checkPortShape(where, ref, StringAdapterKinds(), storeNames, "answers get"); err != nil {
		return HandPort{}, err
	}

	valueField, err := oneFieldOf(where, ref, "value", ref.Value, stringFieldRule, byName)
	if err != nil {
		return HandPort{}, err
	}

	return HandPort{
		Name:       ref.Name,
		Snake:      rustname.Snake(ref.Name),
		Kind:       StringPortKind,
		Value:      ref.Value,
		ValueField: valueField,
		Adapters:   *ref.Adapters,
		Methods:    []HandMethod{{Name: "get", Ident: "get", Reply: ref.Value}},
	}, nil
}

func parseVerifierPort(where string, ref portRef, byName map[string]TypeDef, storeNames map[string]bool) (HandPort, error) {
	if err := checkPortShape(where, ref, VerifierAdapterKinds(), storeNames, "answers verify"); err != nil {
		return HandPort{}, err
	}

	jwks, err := jwksOf(where, ref)
	if err != nil {
		return HandPort{}, err
	}

	if ref.Subject == "" {
		return HandPort{}, fmt.Errorf("reading %s: verifier port %q names no subject, a verifier declares the schema it answers when it accepts an offered string", where, ref.Name)
	}

	subject, ok := byName[ref.Subject]
	if !ok {
		return HandPort{}, fmt.Errorf("reading %s: verifier port %q names subject %q, which is not a schema of components.schemas", where, ref.Name, ref.Subject)
	}

	if len(subject.Fields) == 0 {
		return HandPort{}, fmt.Errorf("reading %s: verifier port %q names subject %q, which declares no properties, a verifier that answers nothing tells the controller nothing", where, ref.Name, ref.Subject)
	}

	for _, field := range subject.Fields {
		if field.Type.Kind != "string" || field.Optional {
			return HandPort{}, fmt.Errorf("reading %s: verifier port %q names subject %q, whose property %q is not a required string, every property of a subject is a required string because an adapter reads it off what it verified", where, ref.Name, ref.Subject, field.Name)
		}
	}

	if holds(*ref.Adapters, VerifierAdapterJwks) && !declaresProperty(subject, JwksEmailClaim) {
		return HandPort{}, fmt.Errorf("reading %s: verifier port %q lists the jwks adapter and its subject %q declares no %s property, a jwks verifier accepts a token only when its %s claim is present", where, ref.Name, ref.Subject, JwksEmailClaim, JwksEmailClaim)
	}

	return HandPort{
		Name:          ref.Name,
		Snake:         rustname.Snake(ref.Name),
		Kind:          VerifierPortKind,
		Subject:       ref.Subject,
		SubjectFields: subject.Fields,
		JwksURL:       jwks.URL,
		JwksIssuers:   jwks.Issuers,
		Adapters:      *ref.Adapters,
		Methods: []HandMethod{
			{
				Name:   "verify",
				Ident:  "verify",
				Params: []HandParam{{Ident: "offered", Type: "&str"}},
				Reply:  ref.Subject,
			},
		},
	}, nil
}

const JwksEmailClaim = "email"

func declaresProperty(t TypeDef, name string) bool {
	for _, field := range t.Fields {
		if field.Name == name {
			return true
		}
	}

	return false
}

func jwksOf(where string, ref portRef) (jwksBlock, error) {
	listed := holds(*ref.Adapters, VerifierAdapterJwks)

	if !listed && ref.Jwks != nil {
		return jwksBlock{}, fmt.Errorf("reading %s: verifier port %q declares a jwks block while its adapters do not list jwks, a block no adapter reads is a declaration nobody honours", where, ref.Name)
	}

	if !listed {
		return jwksBlock{}, nil
	}

	if ref.Jwks == nil || ref.Jwks.URL == "" {
		return jwksBlock{}, fmt.Errorf("reading %s: verifier port %q lists the jwks adapter and names no jwks url, a jwks verifier fetches its key set from the url the spec declares", where, ref.Name)
	}

	if len(ref.Jwks.Issuers) == 0 {
		return jwksBlock{}, fmt.Errorf("reading %s: verifier port %q lists the jwks adapter and names no jwks issuers, a jwks verifier accepts a token only from an issuer the spec declares", where, ref.Name)
	}

	return *ref.Jwks, nil
}

type oneFieldRule struct {
	fieldKind string
	names     string
	carries   string
	holds     string
}

var clockFieldRule = oneFieldRule{
	fieldKind: "integer",
	names:     "a clock declaration names the two schemas it speaks",
	carries:   "a clock reads and writes one number",
	holds:     "a clock counts in whole units",
}

var stringFieldRule = oneFieldRule{
	fieldKind: "string",
	names:     "a string declaration names the one schema it answers",
	carries:   "a string port answers one string",
	holds:     "a string port reads one config string",
}

func oneFieldOf(where string, ref portRef, label, name string, rule oneFieldRule, byName map[string]TypeDef) (string, error) {
	if name == "" {
		return "", fmt.Errorf("reading %s: %s port %q names no %s, %s", where, ref.Kind, ref.Name, label, rule.names)
	}

	declared, ok := byName[name]
	if !ok {
		return "", fmt.Errorf("reading %s: %s port %q names %s %q, which is not a schema of components.schemas", where, ref.Kind, ref.Name, label, name)
	}

	if len(declared.Fields) != 1 {
		return "", fmt.Errorf("reading %s: %s port %q names %s %q, which declares %d properties, %s so its %s carries one property and the engine takes that property's name from the schema", where, ref.Kind, ref.Name, label, name, len(declared.Fields), rule.carries, label)
	}

	field := declared.Fields[0]
	if field.Type.Kind != rule.fieldKind || field.Optional {
		return "", fmt.Errorf("reading %s: %s port %q names %s %q, whose one property %q is %s, %s so that property is a required %s", where, ref.Kind, ref.Name, label, name, field.Name, describeField(field), rule.holds, rule.fieldKind)
	}

	return field.Ident, nil
}

func holds(declared []string, name string) bool {
	for _, entry := range declared {
		if entry == name {
			return true
		}
	}

	return false
}

func describeField(field Field) string {
	if field.Optional {
		return "optional and of type " + field.Type.Kind
	}

	return "of type " + field.Type.Kind
}

func checkPortName(where, kind, name string, storeNames map[string]bool) error {
	if !rustname.IsPascalIdent(name) {
		return fmt.Errorf("reading %s: %s port %q is not a Pascal case Rust ident, a port name starts with an upper case letter and holds letters and digits", where, kind, name)
	}

	if storeNames[name] || strings.HasSuffix(name, SubscribePortSuffix) {
		return fmt.Errorf("reading %s: %s port %q takes the name of a store or subscribe port the engine already emits, name it something else", where, kind, name)
	}

	return nil
}

func parseOperation(path, method string, raw json.RawMessage, schemas map[string]schema, byName, storeTypes map[string]TypeDef, storeNames, handNames map[string]bool) (Operation, error) {
	where := fmt.Sprintf("%s %s", strings.ToUpper(method), path)

	var op operation
	if err := json.Unmarshal(raw, &op); err != nil {
		return Operation{}, fmt.Errorf("reading %s: %w", where, err)
	}

	if op.OperationID == "" {
		return Operation{}, fmt.Errorf("reading %s: operationId is required, it names the controller method", where)
	}

	if op.Controller == "" {
		return Operation{}, fmt.Errorf("reading %s: x-controller is required, it names the controller", where)
	}

	if err := checkName("operationId", op.OperationID); err != nil {
		return Operation{}, fmt.Errorf("reading %s: %w", where, err)
	}

	if err := checkName("x-controller", op.Controller); err != nil {
		return Operation{}, fmt.Errorf("reading %s: %w", where, err)
	}

	auth, err := parseAuth(where, op)
	if err != nil {
		return Operation{}, err
	}

	stream, source, err := parseStream(where, method, op, storeTypes)
	if err != nil {
		return Operation{}, err
	}

	params, query, err := parseParams(where, path, op)
	if err != nil {
		return Operation{}, err
	}

	body, err := parseBody(where, op, schemas)
	if err != nil {
		return Operation{}, err
	}

	if stream && body != "" {
		return Operation{}, fmt.Errorf("reading %s: an x-stream operation takes no request body", where)
	}

	response, status, err := parseResponse(where, op, schemas, stream)
	if err != nil {
		return Operation{}, err
	}

	if stream && response == "" {
		return Operation{}, fmt.Errorf("reading %s: an x-stream operation needs a 2xx response with a %s schema, it is the event type", where, eventStreamContent)
	}

	if stream {
		if err := checkStreamMapping(where, response, source.From, byName); err != nil {
			return Operation{}, err
		}
	}

	ports, err := parsePorts(where, op, stream, response, storeNames, handNames)
	if err != nil {
		return Operation{}, err
	}

	return Operation{
		ID:             op.OperationID,
		Ident:          rustname.Snake(op.OperationID),
		Summary:        op.Summary,
		Method:         strings.ToUpper(method),
		MethodLower:    method,
		Path:           path,
		Params:         params,
		Query:          query,
		Body:           body,
		Response:       response,
		Status:         status,
		InvalidStatus:  invalidStatus(op),
		Controller:     op.Controller,
		Ports:          ports,
		Auth:           auth,
		Stream:         stream,
		StreamFrom:     source.From.Name,
		StreamKey:      source.Key,
		StreamAdapters: source.Adapters,
	}, nil
}

func parseAuth(where string, op operation) (bool, error) {
	switch op.Auth {
	case "":
		return false, nil
	case AuthBearer:
		return true, nil
	default:
		return false, fmt.Errorf("reading %s: x-auth is %q, the only value is %q", where, op.Auth, AuthBearer)
	}
}

type streamSource struct {
	From     TypeDef
	Key      string
	Adapters []string
}

func parseStream(where, method string, op operation, stores map[string]TypeDef) (bool, streamSource, error) {
	if len(op.Stream) == 0 {
		return false, streamSource{}, nil
	}

	var word string
	if err := json.Unmarshal(op.Stream, &word); err == nil {
		return false, streamSource{}, fmt.Errorf("reading %s: x-stream is %q, it is an object naming from, key and adapters", where, word)
	}

	var declared struct {
		From     string    `json:"from"`
		Key      string    `json:"key"`
		Adapters *[]string `json:"adapters"`
	}

	if err := json.Unmarshal(op.Stream, &declared); err != nil {
		return false, streamSource{}, fmt.Errorf("reading %s: x-stream is an object naming from, key and adapters: %w", where, err)
	}

	if method != "get" {
		return false, streamSource{}, fmt.Errorf("reading %s: x-stream is only allowed on a GET operation", where)
	}

	if declared.From == "" {
		return false, streamSource{}, fmt.Errorf("reading %s: x-stream names no from, from names the x-store schema whose saves feed this stream", where)
	}

	source, stored := stores[declared.From]
	if !stored {
		return false, streamSource{}, fmt.Errorf("reading %s: x-stream reads from %q, which is not an x-store schema, the stores are %s", where, declared.From, list(sortedKeys(stores)))
	}

	if err := checkStreamKey(where, declared.Key, source); err != nil {
		return false, streamSource{}, err
	}

	if declared.Adapters == nil {
		return false, streamSource{}, fmt.Errorf("reading %s: x-stream names no adapters, adapters lists which of %s the engine emits", where, list(FeedAdapterKinds()))
	}

	if len(*declared.Adapters) == 0 {
		return false, streamSource{}, fmt.Errorf("reading %s: x-stream names an empty adapters list, a feed nobody can build is a feed nobody can use", where)
	}

	for _, kind := range *declared.Adapters {
		if kind != FeedAdapterMemory {
			return false, streamSource{}, fmt.Errorf("reading %s: x-stream names adapter kind %q, a feed adapter is one of %s", where, kind, list(FeedAdapterKinds()))
		}
	}

	return true, streamSource{From: source, Key: declared.Key, Adapters: *declared.Adapters}, nil
}

func checkStreamKey(where, key string, source TypeDef) error {
	if key == "" {
		return fmt.Errorf("reading %s: x-stream names no key, key names the required string property of %q whose value a saved record is published under", where, source.Name)
	}

	if err := checkStoreField(source.Name, "x-stream key", key, source.Fields); err != nil {
		return fmt.Errorf("reading %s: %w", where, err)
	}

	return nil
}

func checkStreamMapping(where, event string, source TypeDef, byName map[string]TypeDef) error {
	from := source.Name
	carried := map[string]Field{}
	for _, f := range source.Fields {
		carried[f.Name] = f
	}

	for _, f := range byName[event].Fields {
		held, ok := carried[f.Name]
		if !ok {
			return fmt.Errorf("reading %s: the stream carries %q whose property %q is not a property of %q, a saved record fills the event it publishes field by field", where, event, f.Name, from)
		}

		if held.Type.Kind != f.Type.Kind {
			return fmt.Errorf("reading %s: the stream carries %q whose property %q is a %s and %q declares it a %s", where, event, f.Name, f.Type.Kind, from, held.Type.Kind)
		}
	}

	return nil
}

func parsePorts(where string, op operation, stream bool, response string, storeNames, handNames map[string]bool) ([]string, error) {
	subscribe := ""
	if stream {
		subscribe = response + SubscribePortSuffix
	}

	ports := make([]string, 0, len(op.Ports))
	for _, ref := range op.Ports {
		ports = append(ports, ref.Name)
	}

	for _, port := range ports {
		if storeNames[port] || handNames[port] || (subscribe != "" && port == subscribe) {
			continue
		}

		if strings.HasSuffix(port, SubscribePortSuffix) {
			return nil, fmt.Errorf("reading %s: x-ports names %q, a subscribe port is %s of an x-stream operation's response", where, port, "<Event>"+SubscribePortSuffix)
		}
	}

	if subscribe != "" {
		ports = union(ports, []string{subscribe})
	}

	sort.Strings(ports)

	return ports, nil
}

func parseParams(where, path string, op operation) ([]Param, []QueryParam, error) {
	declared := map[string]Param{}
	query := []QueryParam{}
	seenQuery := map[string]bool{}

	for _, p := range op.Parameters {
		if p.In != "path" && p.In != "query" {
			continue
		}

		kind := string(p.Schema.Type)
		if kind != "string" && kind != "integer" {
			return nil, nil, fmt.Errorf("reading %s: %s parameter %q must be a string or an integer, got %q", where, p.In, p.Name, kind)
		}

		if keyword := boundKeyword(p.Schema); keyword != "" {
			return nil, nil, fmt.Errorf("reading %s: %s parameter %q declares %s, the engine checks enum, minLength and maxLength on a request body property only", where, p.In, p.Name, keyword)
		}

		if err := checkName(p.In+" parameter", p.Name); err != nil {
			return nil, nil, fmt.Errorf("reading %s: %w", where, err)
		}

		if p.In == "path" {
			declared[p.Name] = Param{Name: p.Name, Ident: rustname.Snake(p.Name), Kind: kind}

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

func boundKeyword(s schema) string {
	switch {
	case s.Enum != nil:
		return "enum"
	case s.MinLength != nil:
		return "minLength"
	case s.MaxLength != nil:
		return "maxLength"
	default:
		return ""
	}
}

func parseBody(where string, op operation, schemas map[string]schema) (string, error) {
	c, ok := op.RequestBody.Content[jsonContent]
	if !ok {
		return "", nil
	}

	if c.Schema.Ref == "" {
		return "", fmt.Errorf("reading %s: the request body must $ref a component schema", where)
	}

	name, err := refName(c.Schema.Ref, schemas)
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", where, err)
	}

	return name, nil
}

func parseResponse(where string, op operation, schemas map[string]schema, stream bool) (string, int, error) {
	codes := sortedKeys(op.Responses)

	contentType := jsonContent
	if stream {
		contentType = eventStreamContent
	}

	for _, code := range codes {
		var status int
		if _, err := fmt.Sscanf(code, "%d", &status); err != nil || status < 200 || status > 299 {
			continue
		}

		c, ok := op.Responses[code].Content[contentType]
		if !ok {
			return "", status, nil
		}

		if c.Schema.Ref == "" {
			return "", 0, fmt.Errorf("reading %s: the %s response must $ref a component schema", where, code)
		}

		name, err := refName(c.Schema.Ref, schemas)
		if err != nil {
			return "", 0, fmt.Errorf("reading %s: %w", where, err)
		}

		return name, status, nil
	}

	return "", 0, fmt.Errorf("reading %s: a 2xx response is required", where)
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

func groupControllers(ops []Operation) []Controller {
	byName := map[string]*Controller{}

	for _, op := range ops {
		c, ok := byName[op.Controller]
		if !ok {
			c = &Controller{Name: op.Controller, Snake: rustname.Snake(op.Controller), Pascal: rustname.Pascal(op.Controller)}
			byName[op.Controller] = c
		}

		c.Operations = append(c.Operations, op)
		c.Ports = union(c.Ports, op.Ports)
	}

	controllers := make([]Controller, 0, len(byName))
	for _, name := range sortedKeys(byName) {
		controllers = append(controllers, *byName[name])
	}

	return controllers
}

func union(a, b []string) []string {
	seen := map[string]bool{}
	out := []string{}

	for _, s := range append(append([]string{}, a...), b...) {
		if seen[s] {
			continue
		}

		seen[s] = true
		out = append(out, s)
	}

	sort.Strings(out)

	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	return keys
}
