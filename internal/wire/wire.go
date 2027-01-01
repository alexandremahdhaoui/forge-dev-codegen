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

package wire

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
)

type Shape struct {
	Kind    controllers.Kind
	Scalar  string
	Type    string
	Values  []string
	Item    *Shape
	Missing bool

	IsOfTheProgram bool
}

type Field struct {
	Name         string
	Ident        string
	Shape        Shape
	WithoutField string
}

type Message struct {
	Name   string
	Rust   string
	Fields []Field
}

type Source struct {
	Field

	Message string
	Place   string
	Expr    string
}

type Program interface {
	Type(name string) (controllers.Type, bool)
}

type Converter struct {
	Program  Program
	Messages map[string]Message
	Path     func(typeName string) string

	used   map[pair]bool
	hidden map[string]map[string]bool
}

type pair struct {
	into     bool
	message  string
	typeName string
}

type Conversion struct {
	From   string
	Into   string
	Fails  bool
	Fields []Assignment
}

type Assignment struct {
	Ident string
	Code  string
}

type Usage struct {
	Message string
	Read    bool
	Written bool
}

const missingField = `ok_or_else(|| "the field is missing".to_string())`

var plainCall = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_:]*)\(x\)$`)

func (s Shape) String() string {
	switch s.Kind {
	case controllers.Named:
		return s.Type
	case controllers.List, controllers.Map, controllers.Optional:
		return string(s.Kind) + " of " + s.Item.String()
	case controllers.String:
		if len(s.Values) > 0 {
			return "one of " + strings.Join(s.Values, ", ")
		}
	}

	return string(s.Kind)
}

func (c *Converter) Input(sources []Source, typeName string, renames map[string]string, fault func(place string) string) ([]Assignment, error) {
	t, _ := c.Program.Type(typeName)

	from, err := pairUp(sources, func(s Source) Field { return s.Field }, t, renames)
	if err != nil {
		return nil, refusal.At(err, "request")
	}

	for _, s := range sources {
		if !slices.ContainsFunc(t.Fields, func(f controllers.Field) bool { return from[f.Name].Name == s.Name }) {
			return nil, fmt.Errorf("%s has no field in %s, whose fields are %s, name both alike or map a direct field with request", s.Place, t.Name, t.FieldNames())
		}
	}

	assignments := make([]Assignment, 0, len(t.Fields))

	for _, f := range t.Fields {
		s, known := from[f.Name]
		if !known {
			return nil, fmt.Errorf("%s.%s gets no value, the request carries %s, name both alike or map a direct field with request", t.Name, f.Name, namesOf(sources, func(s Source) string { return s.Name }))
		}

		code, fails, err := c.convert(true, s.Expr, s.Shape, f.Shape)
		if err != nil {
			return nil, fmt.Errorf("%s and %s.%s: %w", s.Place, t.Name, f.Name, err)
		}

		if fails {
			code += ".map_err(" + fault(s.Name) + ")?"
		}

		c.hide(s.Message, s.Field, f)

		assignments = append(assignments, Assignment{Ident: f.Ident, Code: code})
	}

	return assignments, nil
}

func (c *Converter) Output(expr, typeName, message string, renames map[string]string, fault func(place string) string) ([]Assignment, error) {
	t, _ := c.Program.Type(typeName)
	m := c.Messages[message]

	from, err := Pairs(m.Fields, t, renames)
	if err != nil {
		return nil, refusal.At(err, "reply")
	}

	byField := map[string]controllers.Field{}

	for _, f := range t.Fields {
		if target, known := from[f.Name]; known {
			byField[target.Name] = f
		}
	}

	assignments := make([]Assignment, 0, len(m.Fields))

	for _, target := range m.Fields {
		f, known := byField[target.Name]
		if !known && target.WithoutField != "" {
			assignments = append(assignments, Assignment{Ident: target.Ident, Code: target.WithoutField})

			continue
		}

		if !known {
			return nil, fmt.Errorf("%s.%s has no field in %s, whose fields are %s, name both alike or map a direct field with reply", m.Name, target.Name, t.Name, t.FieldNames())
		}

		code, fails, err := c.convert(false, expr+"."+f.Ident, target.Shape, f.Shape)
		if err != nil {
			return nil, fmt.Errorf("%s.%s and %s.%s: %w", m.Name, target.Name, t.Name, f.Name, err)
		}

		if fails {
			code += ".map_err(" + fault(target.Name) + ")?"
		}

		c.hide(message, target, f)

		assignments = append(assignments, Assignment{Ident: target.Ident, Code: code})
	}

	c.use(pair{message: message})

	return assignments, nil
}

func (c *Converter) OutputList(expr string, item controllers.Shape, message string, fault func(place string) string) ([]Assignment, error) {
	m := c.Messages[message]
	if len(m.Fields) != 1 || m.Fields[0].Shape.Kind != controllers.List {
		return nil, fmt.Errorf("the method answers a list and %s is no message with one list as its only field", m.Name)
	}

	target := m.Fields[0]

	code, fails, err := c.convert(false, expr, target.Shape, controllers.Shape{Kind: controllers.List, Item: &item})
	if err != nil {
		return nil, fmt.Errorf("%s.%s and the answer: %w", m.Name, target.Name, err)
	}

	if fails {
		code += ".map_err(" + fault(target.Name) + ")?"
	}

	c.use(pair{message: message})

	return []Assignment{{Ident: target.Ident, Code: code}}, nil
}

func (c *Converter) Whole(expr, typeName, message string) (string, bool, error) {
	return c.convert(false, expr, Shape{Kind: controllers.Named, Type: message}, controllers.Shape{Kind: controllers.Named, Type: typeName})
}

func (c *Converter) WholeInto(expr, message, typeName string) (string, bool, error) {
	return c.convert(true, expr, Shape{Kind: controllers.Named, Type: message}, controllers.Shape{Kind: controllers.Named, Type: typeName})
}

func Pairs(fields []Field, t controllers.Type, renames map[string]string) (map[string]Field, error) {
	return pairUp(fields, func(f Field) Field { return f }, t, renames)
}

func pairUp[T any](fields []T, field func(T) Field, t controllers.Type, renames map[string]string) (map[string]T, error) {
	byName, byIdent := map[string]T{}, map[string]T{}
	for _, f := range fields {
		byName[field(f).Name], byIdent[field(f).Ident] = f, f
	}

	paired := map[string]T{}
	renamed := map[string]bool{}

	for _, name := range slices.Sorted(maps.Keys(renames)) {
		f, known := t.Field(name)
		if !known {
			return nil, refusal.At(fmt.Errorf("the mapping names %q, the fields of %s are %s", name, t.Name, t.FieldNames()), name)
		}

		target, known := byName[renames[name]]
		if !known {
			return nil, refusal.At(fmt.Errorf("the mapping gives %s.%s the field %q, the fields are %s", t.Name, name, renames[name], namesOf(fields, func(f T) string { return field(f).Name })), name)
		}

		if field(target).Ident == f.Ident {
			return nil, refusal.At(fmt.Errorf("the mapping names %q for a field with the same name, leave the entry out", name), name)
		}

		if renamed[renames[name]] {
			return nil, refusal.At(fmt.Errorf("the mapping names %q twice, one field has one place", renames[name]), name)
		}

		renamed[renames[name]] = true
		paired[name] = target
	}

	for _, f := range t.Fields {
		if _, mapped := renames[f.Name]; mapped {
			continue
		}

		if target, known := byIdent[f.Ident]; known && !renamed[field(target).Name] {
			paired[f.Name] = target
		}
	}

	return paired, nil
}

func namesOf[T any](entries []T, name func(T) string) string {
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, name(entry))
	}

	slices.Sort(names)

	if len(names) == 0 {
		return "no field"
	}

	return strings.Join(names, ", ")
}

func (c *Converter) use(p pair) bool {
	if c.used == nil {
		c.used = map[pair]bool{}
	}

	seen := c.used[p]
	c.used[p] = true

	return seen
}

func (c *Converter) convert(into bool, expr string, w Shape, t controllers.Shape) (string, bool, error) {
	if w.Missing && t.Kind != controllers.Optional {
		return c.present(into, expr, w, t)
	}

	if w.Missing {
		present := w
		present.Missing = false
		w = Shape{Kind: controllers.Optional, Item: &present}
	}

	if w.IsOfTheProgram && w.Kind == t.Kind && w.Type == t.Type {
		return expr, false, nil
	}

	if t.Kind == controllers.Named {
		if named, _ := c.Program.Type(t.Type); named.IsEnum() {
			return c.convertEnum(into, expr, w, named)
		}
	}

	if w.Kind != t.Kind || w.IsOfTheProgram {
		return "", false, fmt.Errorf("outside it is %s, and in %s it is %s", w, controllers.File, t)
	}

	switch t.Kind {
	case controllers.Named:
		return c.convertNamed(into, expr, w.Type, t.Type)
	case controllers.Optional, controllers.List, controllers.Map:
		return c.convertInside(into, expr, w, t)
	case controllers.String:
		if !into && len(w.Values) > 0 {
			return "", false, fmt.Errorf("outside it is %s, and in %s it is any text, declare a type with enum there", w, controllers.File)
		}
	case controllers.Integer:
		code, fails := convertInteger(into, expr, w.Scalar)

		return code, fails, nil
	case controllers.Number:
		if w.Scalar == "f32" && into {
			return "f64::from(" + expr + ")", false, nil
		}

		if w.Scalar == "f32" {
			return expr + " as f32", false, nil
		}
	}

	return expr, false, nil
}

func (c *Converter) present(into bool, expr string, w Shape, t controllers.Shape) (string, bool, error) {
	w.Missing = false

	code, fails, err := c.convert(into, "x", w, t)
	if err != nil {
		return "", false, err
	}

	if !into {
		outside, fails, err := c.convert(into, expr, w, t)
		if err != nil || !fails {
			return "Some(" + outside + ")", false, err
		}

		return outside + ".map(Some)", true, nil
	}

	expr += "." + missingField

	switch {
	case fails:
		return expr + ".and_then(" + closure(code) + ")", true, nil
	case code != "x":
		return expr + ".map(" + closure(code) + ")", true, nil
	default:
		return expr, true, nil
	}
}

func convertInteger(into bool, expr, scalar string) (string, bool) {
	const tooLarge = `.map_err(|_| "the number is out of range".to_string())`

	switch {
	case scalar == "":
		return expr, false
	case !into:
		return scalar + "::try_from(" + expr + ")" + tooLarge, true
	case scalar == "u64":
		return "i64::try_from(" + expr + ")" + tooLarge, true
	default:
		return "i64::from(" + expr + ")", false
	}
}

func (c *Converter) convertEnum(into bool, expr string, w Shape, t controllers.Type) (string, bool, error) {
	if w.Kind != controllers.String {
		return "", false, fmt.Errorf("outside it is %s, and in %s it is %s, one of %s", w, controllers.File, t.Name, strings.Join(t.Values, ", "))
	}

	if into {
		if at := slices.IndexFunc(w.Values, func(value string) bool { return !slices.Contains(t.Values, value) }); at >= 0 {
			return "", false, fmt.Errorf("outside it can be %q, and %s has only %s", w.Values[at], t.Name, strings.Join(t.Values, ", "))
		}

		return expr + ".parse::<" + c.Path(t.Name) + ">()", true, nil
	}

	if at := slices.IndexFunc(t.Values, func(value string) bool { return !slices.Contains(w.Values, value) }); at >= 0 && len(w.Values) > 0 {
		return "", false, fmt.Errorf("%s has the value %q, and outside it is one of %s", t.Name, t.Values[at], strings.Join(w.Values, ", "))
	}

	return expr + ".as_str().to_string()", false, nil
}

func (c *Converter) convertNamed(into bool, expr, message, typeName string) (string, bool, error) {
	p := pair{into: into, message: message, typeName: typeName}

	if !c.use(p) {
		if _, err := c.conversion(p); err != nil {
			return "", false, fmt.Errorf("%s and %s differ: %w", message, typeName, err)
		}
	}

	if !c.fails(p, map[pair]bool{}) {
		return expr + ".into()", false, nil
	}

	return c.target(p) + "::try_from(" + expr + ")", true, nil
}

func (c *Converter) target(p pair) string {
	if p.into {
		return c.Path(p.typeName)
	}

	return c.Messages[p.message].Rust
}

func (c *Converter) convertInside(into bool, expr string, w Shape, t controllers.Shape) (string, bool, error) {
	code, fails, err := c.convert(into, "x", *w.Item, *t.Item)
	if err != nil {
		return "", false, err
	}

	if code == "x" && t.Kind != controllers.Map {
		return expr, false, nil
	}

	switch {
	case t.Kind == controllers.Optional && fails:
		return expr + ".map(" + closure(code) + ").transpose()", true, nil
	case t.Kind == controllers.Optional:
		return expr + ".map(" + closure(code) + ")", false, nil
	case t.Kind == controllers.List && fails:
		return expr + ".into_iter().map(" + closure(code) + ").collect::<Result<_, String>>()", true, nil
	case t.Kind == controllers.List:
		return expr + ".into_iter().map(" + closure(code) + ").collect()", false, nil
	case fails:
		return expr + ".into_iter().map(|(key, x)| " + code + ".map(|x| (key, x))).collect::<Result<_, String>>()", true, nil
	case code == "x":
		return expr + ".into_iter().collect()", false, nil
	default:
		return expr + ".into_iter().map(|(key, x)| (key, " + code + ")).collect()", false, nil
	}
}

func closure(code string) string {
	if call := plainCall.FindStringSubmatch(code); call != nil {
		return call[1]
	}

	return "|x| " + code
}

func (c *Converter) fails(p pair, followed map[pair]bool) bool {
	if followed[p] {
		return false
	}

	followed[p] = true
	t, _ := c.Program.Type(p.typeName)

	return slices.ContainsFunc(c.Messages[p.message].Fields, func(w Field) bool {
		at := slices.IndexFunc(t.Fields, func(f controllers.Field) bool { return f.Ident == w.Ident })

		return at >= 0 && c.leafFails(p.into, w.Shape, t.Fields[at].Shape, followed)
	})
}

func (c *Converter) leafFails(into bool, w Shape, t controllers.Shape, followed map[pair]bool) bool {
	if w.Missing && into && t.Kind != controllers.Optional {
		return true
	}

	if w.IsOfTheProgram {
		return false
	}

	if t.Kind == controllers.Optional && w.Missing {
		w.Missing = false

		return c.leafFails(into, w, *t.Item, followed)
	}

	switch t.Kind {
	case controllers.Named:
		if named, _ := c.Program.Type(t.Type); named.IsEnum() {
			return into
		}

		return c.fails(pair{into: into, message: w.Type, typeName: t.Type}, followed)
	case controllers.Optional, controllers.List, controllers.Map:
		return w.Item != nil && c.leafFails(into, *w.Item, *t.Item, followed)
	case controllers.Integer:
		_, fails := convertInteger(into, "x", w.Scalar)

		return fails
	default:
		return false
	}
}

func (c *Converter) conversion(p pair) (Conversion, error) {
	m := c.Messages[p.message]
	nested := func(place string) string { return `|cause| format!("` + place + `: {cause}")` }

	conversion := Conversion{From: m.Rust, Into: c.Path(p.typeName), Fails: c.fails(p, map[pair]bool{})}

	if !p.into {
		conversion.From, conversion.Into = conversion.Into, conversion.From

		fields, err := c.Output("v", p.typeName, p.message, nil, nested)
		conversion.Fields = fields

		return conversion, err
	}

	sources := make([]Source, 0, len(m.Fields))
	for _, f := range m.Fields {
		sources = append(sources, Source{Field: f, Message: p.message, Place: m.Name + "." + f.Name, Expr: "v." + f.Ident})
	}

	fields, err := c.Input(sources, p.typeName, nil, nested)
	conversion.Fields = fields

	return conversion, err
}

func (c *Converter) Conversions() ([]Conversion, error) {
	conversions := []Conversion{}

	for _, p := range slices.SortedFunc(maps.Keys(c.used), func(a, b pair) int {
		return strings.Compare(fmt.Sprint(a), fmt.Sprint(b))
	}) {
		if p.typeName == "" {
			continue
		}

		conversion, err := c.conversion(p)
		if err != nil {
			return nil, err
		}

		conversions = append(conversions, conversion)
	}

	return conversions, nil
}

func (c *Converter) Read(message string) { c.use(pair{into: true, message: message}) }

func (c *Converter) Usages() []Usage {
	byName := map[string]*Usage{}

	var add func(name string, into bool)

	var inside func(s Shape, into bool)

	inside = func(s Shape, into bool) {
		if s.Item != nil {
			inside(*s.Item, into)
		} else if s.Kind == controllers.Named {
			add(s.Type, into)
		}
	}

	add = func(name string, into bool) {
		usage, known := byName[name]
		if !known {
			usage = &Usage{Message: name}
			byName[name] = usage
		}

		if into && usage.Read || !into && usage.Written {
			return
		}

		usage.Read, usage.Written = usage.Read || into, usage.Written || !into

		for _, f := range c.Messages[name].Fields {
			inside(f.Shape, into)
		}
	}

	for p := range c.used {
		add(p.message, p.into)
	}

	usages := make([]Usage, 0, len(byName))
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		usages = append(usages, *byName[name])
	}

	return usages
}

func (c Conversion) Rust() string {
	fields, binding := "", "v"
	if len(c.Fields) == 0 {
		binding = "_"
	}

	for _, field := range c.Fields {
		fields += "            " + field.Rust() + ",\n"
	}

	if c.Fails {
		return "impl TryFrom<" + c.From + "> for " + c.Into + " {\n    type Error = String;\n\n    fn try_from(" + binding + ": " + c.From + ") -> Result<Self, String> {\n        Ok(Self {\n" + fields + "        })\n    }\n}\n"
	}

	return "impl From<" + c.From + "> for " + c.Into + " {\n    fn from(" + binding + ": " + c.From + ") -> Self {\n        Self {\n" + fields + "        }\n    }\n}\n"
}

func (a Assignment) Rust() string {
	if a.Code == a.Ident {
		return a.Ident
	}

	return a.Ident + ": " + a.Code
}

func Literal(rustType string, fields []Assignment) string {
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		parts = append(parts, field.Rust())
	}

	return rustType + " { " + strings.Join(parts, ", ") + " }"
}
