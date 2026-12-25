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

package grpcrust

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
)

var scalarTypes = map[string]bool{
	"double": true, "float": true, "int32": true, "int64": true, "uint32": true, "uint64": true,
	"sint32": true, "sint64": true, "fixed32": true, "fixed64": true, "sfixed32": true, "sfixed64": true,
	"bool": true, "string": true, "bytes": true,
}

type tokenKind string

const (
	tokIdent tokenKind = "ident"
	tokPunct tokenKind = "punct"
	tokNum   tokenKind = "num"
	tokStr   tokenKind = "str"
)

type token struct {
	kind tokenKind
	text string
	line int
}

func lex(doc []byte) ([]token, error) {
	tokens := []token{}
	runes := []rune(string(doc))
	line, counted := 0, 0

	for i := 0; i < len(runes); i++ {
		r := runes[i]
		line += strings.Count(string(runes[counted:i]), "\n")
		counted = i

		switch {
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			continue
		case r == '/' && i+1 < len(runes) && runes[i+1] == '/':
			for i < len(runes) && runes[i] != '\n' {
				i++
			}
		case r == '/' && i+1 < len(runes) && runes[i+1] == '*':
			i += 2

			for i+1 < len(runes) && (runes[i] != '*' || runes[i+1] != '/') {
				i++
			}

			i++
		case r == '"' || r == '\'':
			quote := r
			j := i + 1

			for j < len(runes) && runes[j] != quote {
				j++
			}

			if j >= len(runes) {
				return nil, refusal.At(fmt.Errorf("parsing the proto document: unterminated string literal"), line)
			}

			tokens = append(tokens, token{kind: tokStr, text: string(runes[i+1 : j]), line: line})
			i = j
		case unicode.IsLetter(r) || r == '_':
			j := i

			for j < len(runes) && (unicode.IsLetter(runes[j]) || unicode.IsDigit(runes[j]) || runes[j] == '_') {
				j++
			}

			tokens = append(tokens, token{kind: tokIdent, text: string(runes[i:j]), line: line})
			i = j - 1
		case unicode.IsDigit(r):
			j := i

			for j < len(runes) && (unicode.IsDigit(runes[j]) || runes[j] == '.') {
				j++
			}

			tokens = append(tokens, token{kind: tokNum, text: string(runes[i:j]), line: line})
			i = j - 1
		case strings.ContainsRune("{}();=.,[]<>", r):
			tokens = append(tokens, token{kind: tokPunct, text: string(r), line: line})
		default:
			return nil, refusal.At(fmt.Errorf("parsing the proto document: unexpected character %q", string(r)), line)
		}
	}

	return tokens, nil
}

type parser struct {
	tokens []token
	pos    int
}

func (p *parser) atEnd() bool {
	return p.pos >= len(p.tokens)
}

func (p *parser) peek() (token, bool) {
	if p.atEnd() {
		return token{}, false
	}

	return p.tokens[p.pos], true
}

func (p *parser) line() int { return p.tokens[max(p.pos, 1)-1].line }

func (p *parser) next() (token, error) {
	t, ok := p.peek()
	if !ok {
		return token{}, fmt.Errorf("parsing the proto document: unexpected end of input")
	}

	p.pos++

	return t, nil
}

func (p *parser) expectPunct(text string) error {
	t, err := p.next()
	if err != nil {
		return err
	}

	if t.kind != tokPunct || t.text != text {
		return fmt.Errorf("parsing the proto document: expected %q, got %q", text, t.text)
	}

	return nil
}

func (p *parser) expectIdent() (string, error) {
	t, err := p.next()
	if err != nil {
		return "", err
	}

	if t.kind != tokIdent {
		return "", fmt.Errorf("parsing the proto document: expected an identifier, got %q", t.text)
	}

	return t.text, nil
}

func Parse(doc []byte) (*Spec, error) {
	tokens, err := lex(doc)
	if err != nil {
		return nil, err
	}

	p := &parser{tokens: tokens}
	spec := &Spec{}

	for !p.atEnd() {
		if err := spec.readDeclaration(p); err != nil {
			return nil, refusal.At(err, p.line())
		}
	}

	if err := validateReferences(spec); err != nil {
		return nil, err
	}

	return spec, nil
}

func (s *Spec) readDeclaration(p *parser) error {
	t, err := p.next()
	if err != nil {
		return err
	}

	if t.kind != tokIdent {
		return fmt.Errorf("parsing the proto document: unexpected token %q at the top level", t.text)
	}

	switch t.text {
	case "syntax":
		return parseSyntax(p)
	case "package":
		s.PackageLine = t.line
		s.Package, err = parsePackage(p)

		return err
	case "message":
		m, err := parseMessage(p)
		s.Messages = append(s.Messages, m)

		return err
	case "service":
		service, err := parseService(p)
		s.Services = append(s.Services, service)

		return err
	case "import":
		return fmt.Errorf("parsing the proto document: import is not supported, inline every message and service in one file")
	case "option", "enum", "extend":
		return fmt.Errorf("parsing the proto document: %s is not supported", t.text)
	default:
		return fmt.Errorf("parsing the proto document: unexpected top level declaration %q", t.text)
	}
}

func parseSyntax(p *parser) error {
	if err := p.expectPunct("="); err != nil {
		return err
	}

	t, err := p.next()
	if err != nil {
		return err
	}

	if t.kind != tokStr || t.text != "proto3" {
		return fmt.Errorf("parsing the proto document: only syntax %q is supported, got %q", "proto3", t.text)
	}

	return p.expectPunct(";")
}

func parsePackage(p *parser) (string, error) {
	parts := []string{}

	name, err := p.expectIdent()
	if err != nil {
		return "", err
	}

	parts = append(parts, name)

	for {
		t, ok := p.peek()
		if !ok || t.kind != tokPunct || t.text != "." {
			break
		}

		if _, err := p.next(); err != nil {
			return "", err
		}

		name, err := p.expectIdent()
		if err != nil {
			return "", err
		}

		parts = append(parts, name)
	}

	if err := p.expectPunct(";"); err != nil {
		return "", err
	}

	return strings.Join(parts, "."), nil
}

func parseMessage(p *parser) (Message, error) {
	name, err := p.expectIdent()
	if err != nil {
		return Message{}, err
	}

	if err := p.expectPunct("{"); err != nil {
		return Message{}, err
	}

	msg := Message{Name: name, Line: p.line()}

	for {
		t, ok := p.peek()
		if !ok {
			return Message{}, fmt.Errorf("parsing message %q: unterminated message body", name)
		}

		if t.kind == tokPunct && t.text == "}" {
			if _, err := p.next(); err != nil {
				return Message{}, err
			}

			break
		}

		field, err := parseField(p, name)
		if err != nil {
			return Message{}, err
		}

		msg.Fields = append(msg.Fields, field)
	}

	return msg, nil
}

func parseField(p *parser, messageName string) (Field, error) {
	t, err := p.next()
	if err != nil {
		return Field{}, err
	}

	if t.kind != tokIdent {
		return Field{}, fmt.Errorf("parsing message %q: expected a field type, got %q", messageName, t.text)
	}

	repeated := t.text == "repeated"

	if repeated {
		t, err = p.next()
		if err != nil {
			return Field{}, err
		}

		if t.kind != tokIdent {
			return Field{}, fmt.Errorf("parsing message %q: expected a field type after repeated, got %q", messageName, t.text)
		}

		if t.text == "repeated" {
			return Field{}, fmt.Errorf("parsing message %q: repeated repeated is not supported, a field is repeated once", messageName)
		}
	}

	switch t.text {
	case "map":
		return Field{}, fmt.Errorf("parsing message %q: map fields are not supported", messageName)
	case "oneof":
		return Field{}, fmt.Errorf("parsing message %q: oneof is not supported", messageName)
	case "message":
		return Field{}, fmt.Errorf("parsing message %q: nested messages are not supported", messageName)
	case "enum":
		return Field{}, fmt.Errorf("parsing message %q: nested enums are not supported", messageName)
	case "reserved":
		return Field{}, fmt.Errorf("parsing message %q: reserved is not supported", messageName)
	}

	typeName := t.text

	if next, ok := p.peek(); ok && next.kind == tokPunct && next.text == "." {
		return Field{}, fmt.Errorf("parsing message %q: qualified field type %q is not supported, inline every message in one file", messageName, typeName)
	}

	fieldName, err := p.expectIdent()
	if err != nil {
		return Field{}, err
	}

	if err := p.expectPunct("="); err != nil {
		return Field{}, err
	}

	numTok, err := p.next()
	if err != nil {
		return Field{}, err
	}

	if numTok.kind != tokNum {
		return Field{}, fmt.Errorf("parsing field %q of message %q: expected a field number, got %q", fieldName, messageName, numTok.text)
	}

	number, err := strconv.Atoi(numTok.text)
	if err != nil {
		return Field{}, fmt.Errorf("parsing field %q of message %q: %w", fieldName, messageName, err)
	}

	if next, ok := p.peek(); ok && next.kind == tokPunct && next.text == "[" {
		return Field{}, fmt.Errorf("parsing field %q of message %q: options in square brackets are not supported, the engine checks no rule of a field", fieldName, messageName)
	}

	if err := p.expectPunct(";"); err != nil {
		return Field{}, err
	}

	field := Field{Name: fieldName, Number: number, Repeated: repeated, Line: t.line}

	if scalarTypes[typeName] {
		field.Kind = FieldScalar
		field.Scalar = typeName
	} else {
		field.Kind = FieldMessage
		field.Message = typeName
	}

	return field, nil
}

func parseService(p *parser) (Service, error) {
	name, err := p.expectIdent()
	if err != nil {
		return Service{}, err
	}

	if err := p.expectPunct("{"); err != nil {
		return Service{}, err
	}

	svc := Service{Name: name, Line: p.line()}

	for {
		t, ok := p.peek()
		if !ok {
			return Service{}, fmt.Errorf("parsing service %q: unterminated service body", name)
		}

		if t.kind == tokPunct && t.text == "}" {
			if _, err := p.next(); err != nil {
				return Service{}, err
			}

			break
		}

		rpc, err := parseRpc(p, name)
		if err != nil {
			return Service{}, err
		}

		svc.Rpcs = append(svc.Rpcs, rpc)
	}

	return svc, nil
}

func parseRpc(p *parser, serviceName string) (Rpc, error) {
	kw, err := p.expectIdent()
	if err != nil {
		return Rpc{}, err
	}

	if kw != "rpc" {
		return Rpc{}, fmt.Errorf("parsing service %q: expected rpc, got %q", serviceName, kw)
	}

	line := p.line()

	name, err := p.expectIdent()
	if err != nil {
		return Rpc{}, err
	}

	if err := p.expectPunct("("); err != nil {
		return Rpc{}, err
	}

	request, err := parseRpcType(p, serviceName, name)
	if err != nil {
		return Rpc{}, err
	}

	if err := p.expectPunct(")"); err != nil {
		return Rpc{}, err
	}

	returns, err := p.expectIdent()
	if err != nil {
		return Rpc{}, err
	}

	if returns != "returns" {
		return Rpc{}, fmt.Errorf("parsing rpc %q of service %q: expected returns, got %q", name, serviceName, returns)
	}

	if err := p.expectPunct("("); err != nil {
		return Rpc{}, err
	}

	response, err := parseRpcType(p, serviceName, name)
	if err != nil {
		return Rpc{}, err
	}

	if err := p.expectPunct(")"); err != nil {
		return Rpc{}, err
	}

	rpc := Rpc{Name: name, Request: request, Response: response, Line: line}

	return rpc, finishRpc(p, serviceName, &rpc)
}

func parseRpcType(p *parser, serviceName, rpcName string) (string, error) {
	t, err := p.next()
	if err != nil {
		return "", err
	}

	if t.kind != tokIdent {
		return "", fmt.Errorf("parsing rpc %q of service %q: expected a message type, got %q", rpcName, serviceName, t.text)
	}

	if t.text == "stream" {
		return "", fmt.Errorf("parsing rpc %q of service %q: streaming is not supported", rpcName, serviceName)
	}

	typeName := t.text

	if next, ok := p.peek(); ok && next.kind == tokPunct && next.text == "." {
		return "", fmt.Errorf("parsing rpc %q of service %q: qualified type %q is not supported, inline every message in one file", rpcName, serviceName, typeName)
	}

	return typeName, nil
}

func (r *Rpc) readOptions(p *parser, serviceName string) error {
	for {
		word, err := p.next()
		if err != nil {
			return err
		}

		if word.kind == tokPunct && word.text == "}" {
			return nil
		}

		if word.text != "option" {
			return fmt.Errorf("parsing rpc %q of service %q: expected option or }, got %q", r.Name, serviceName, word.text)
		}

		name, err := p.next()
		if err != nil {
			return err
		}

		if name.text != "idempotency_level" {
			return fmt.Errorf("parsing rpc %q of service %q: the option %q is not supported, the one option of an rpc is idempotency_level", r.Name, serviceName, name.text)
		}

		if err := p.expectPunct("="); err != nil {
			return err
		}

		level, err := p.next()
		if err != nil {
			return err
		}

		if level.text != "NO_SIDE_EFFECTS" {
			return fmt.Errorf("parsing rpc %q of service %q: idempotency_level is %q, the engine reads only NO_SIDE_EFFECTS, which marks an rpc that only reads", r.Name, serviceName, level.text)
		}

		if err := p.expectPunct(";"); err != nil {
			return err
		}

		r.OnlyReads = true
	}
}

func finishRpc(p *parser, serviceName string, rpc *Rpc) error {
	t, ok := p.peek()
	if !ok {
		return fmt.Errorf("parsing the proto document: unexpected end of input in an rpc declaration")
	}

	if t.kind == tokPunct && t.text == ";" {
		_, err := p.next()

		return err
	}

	if t.kind == tokPunct && t.text == "{" {
		if _, err := p.next(); err != nil {
			return err
		}

		return rpc.readOptions(p, serviceName)
	}

	return fmt.Errorf("parsing the proto document: expected ; or {} after an rpc declaration, got %q", t.text)
}

func validateReferences(spec *Spec) error {
	return errors.Join(refuseWrongMessages(spec), refuseWrongRpcs(spec), refuseMessageCycles(spec))
}

func refuseWrongMessages(spec *Spec) error {
	seen := map[string]bool{}
	mistakes := []error{}

	for _, m := range spec.Messages {
		if seen[m.Name] {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("reading the proto document: message %q is declared more than once", m.Name), m.Line))
		}

		seen[m.Name] = true
		seenNumbers := map[int]string{}

		for _, f := range m.Fields {
			if f.Number == 0 {
				mistakes = append(mistakes, refusal.At(fmt.Errorf("reading message %q: field %q has field number 0, proto3 field numbers start at 1", m.Name, f.Name), f.Line))
			}

			if other, ok := seenNumbers[f.Number]; ok && f.Number != 0 {
				mistakes = append(mistakes, refusal.At(fmt.Errorf("reading message %q: field %q and field %q both use field number %d", m.Name, other, f.Name, f.Number), f.Line))
			}

			seenNumbers[f.Number] = f.Name

			if _, ok := messageByName(spec.Messages, f.Message); !ok && f.Kind == FieldMessage {
				mistakes = append(mistakes, refusal.At(fmt.Errorf("reading message %q: field %q references undefined message %q", m.Name, f.Name, f.Message), f.Line))
			}
		}
	}

	return errors.Join(mistakes...)
}

func refuseWrongRpcs(spec *Spec) error {
	mistakes := []error{}

	for _, s := range spec.Services {
		seen := map[string]bool{}

		for _, r := range s.Rpcs {
			if seen[r.Name] {
				mistakes = append(mistakes, refusal.At(fmt.Errorf("reading service %q: rpc %q is declared more than once", s.Name, r.Name), r.Line))
			}

			seen[r.Name] = true

			for _, message := range []string{r.Request, r.Response} {
				if _, ok := messageByName(spec.Messages, message); !ok {
					mistakes = append(mistakes, refusal.At(fmt.Errorf("reading service %q: rpc %q references undefined message %q", s.Name, r.Name, message), r.Line))
				}
			}
		}
	}

	return errors.Join(mistakes...)
}

func refuseMessageCycles(spec *Spec) error {
	const (
		unvisited = 0
		visiting  = 1
		resolved  = 2
	)

	state := map[string]int{}
	path := []string{}

	var walk func(name string) error

	walk = func(name string) error {
		switch state[name] {
		case resolved:
			return nil
		case visiting:
			start := 0

			for i, n := range path {
				if n == name {
					start = i

					break
				}
			}

			cycle := append(append([]string{}, path[start:]...), name)

			first, _ := messageByName(spec.Messages, name)

			return refusal.At(fmt.Errorf("reading the proto document: message cycle %s, a message cannot reach itself through message fields", strings.Join(cycle, " -> ")), first.Line)
		}

		state[name] = visiting
		path = append(path, name)

		m, _ := messageByName(spec.Messages, name)

		for _, f := range m.Fields {
			if f.Kind == FieldMessage {
				if err := walk(f.Message); err != nil {
					return err
				}
			}
		}

		path = path[:len(path)-1]
		state[name] = resolved

		return nil
	}

	for _, m := range spec.Messages {
		if state[m.Name] == unvisited {
			if err := walk(m.Name); err != nil {
				return err
			}
		}
	}

	return nil
}
