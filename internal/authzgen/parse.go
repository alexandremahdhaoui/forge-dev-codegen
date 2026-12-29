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

package authzgen

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yaml12"
)

var ident = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

var parameterTypes = map[string]bool{
	"bool": true, "string": true, "int": true, "uint": true,
	"double": true, "duration": true, "timestamp": true, "ipaddress": true,
}

const parameterTypeList = "bool, string, int, uint, double, duration, timestamp, ipaddress, list<T> or map<T>"

func ParseSpec(doc []byte) (Module, error) {
	var m Module

	if err := checkDocumentShape(doc); err != nil {
		return Module{}, err
	}

	if err := yaml12.DecodeStrict(doc, &m); err != nil {
		return Module{}, fmt.Errorf("reading %s: %w", specFile, err)
	}

	if err := configgen.RefuseASecondDocument(doc); err != nil {
		return Module{}, fmt.Errorf("reading %s: %w", specFile, err)
	}

	if err := m.validate(); err != nil {
		return Module{}, fmt.Errorf("reading %s: %w", specFile, err)
	}

	return m, nil
}

type relationScope struct {
	subjectTypes  []string
	subjectsKnown bool
}

type typeScope struct {
	local     bool
	relations map[string]relationScope
}

type scope map[string]*typeScope

func (s scope) add(name string, local bool) *typeScope {
	if s[name] == nil {
		s[name] = &typeScope{relations: map[string]relationScope{}}
	}

	s[name].local = s[name].local || local

	return s[name]
}

func (s scope) hasRelation(typeName, relation string) bool {
	ts := s[typeName]
	if ts == nil {
		return false
	}

	_, known := ts.relations[relation]

	return known
}

func inEach[T any](key string, entries []T, check func(int, T) error) error {
	mistakes := make([]error, 0, len(entries))
	for i, entry := range entries {
		mistakes = append(mistakes, refusal.At(check(i, entry), key, i))
	}

	return errors.Join(mistakes...)
}

func (m Module) validate() error {
	var name error
	if !ident.MatchString(m.Name) {
		name = refusal.At(fmt.Errorf("module %q is not a lower case identifier, use lower case letters, digits and underscores and start with a letter", m.Name), "module")
	}

	s, wrongScope := m.buildScope()
	wrongNames := errors.Join(name, m.validateConditions(), wrongScope)

	if wrongScope != nil {
		return wrongNames
	}

	relations := func(_ int, t Type) error { return m.validateRelations(s, t) }
	extensions := inEach("extends", m.Extends, func(_ int, e Extension) error {
		if err := inEach("types", e.Types, relations); err != nil {
			return fmt.Errorf("extending module %q: %w", e.Module, err)
		}

		return nil
	})

	wrongRelations := errors.Join(inEach("types", m.Types, relations), extensions)
	if wrongRelations == nil {
		wrongRelations = m.validateCycles()
	}

	return errors.Join(wrongNames, wrongRelations, m.validateVectors(s))
}

func (m Module) conditionNames() map[string]bool {
	names := map[string]bool{}

	for _, c := range m.Conditions {
		names[c.Name] = true
	}

	return names
}

func (m Module) validateConditions() error {
	seen := map[string]bool{}

	return inEach("conditions", m.Conditions, func(_ int, c Condition) error {
		if !ident.MatchString(c.Name) {
			return refusal.At(fmt.Errorf("condition %q is not a lower case identifier", c.Name), "name")
		}

		if seen[c.Name] {
			return refusal.At(fmt.Errorf("condition %q is declared twice", c.Name), "name")
		}

		seen[c.Name] = true

		if strings.TrimSpace(c.Expression) == "" {
			return refusal.At(fmt.Errorf("condition %q has no expression, write the CEL expression it evaluates", c.Name), "expression")
		}

		if len(c.Parameters) == 0 {
			return refusal.At(fmt.Errorf("condition %q declares no parameter, a condition reads at least one typed parameter", c.Name), "parameters")
		}

		return validateParameters(c)
	})
}

func validateParameters(c Condition) error {
	params := map[string]bool{}

	return inEach("parameters", c.Parameters, func(_ int, p Parameter) error {
		if !ident.MatchString(p.Name) {
			return refusal.At(fmt.Errorf("condition %q parameter %q is not a lower case identifier", c.Name, p.Name), "name")
		}

		if params[p.Name] {
			return refusal.At(fmt.Errorf("condition %q parameter %q is declared twice", c.Name, p.Name), "name")
		}

		params[p.Name] = true

		if !isParameterType(p.Type) {
			return refusal.At(fmt.Errorf(
				"condition %q parameter %q has type %q, use %s",
				c.Name, p.Name, p.Type, parameterTypeList,
			), "type")
		}

		return nil
	})
}

func isParameterType(t string) bool {
	if parameterTypes[t] {
		return true
	}

	for _, wrapper := range []string{"list<", "map<"} {
		if strings.HasPrefix(t, wrapper) && strings.HasSuffix(t, ">") {
			return parameterTypes[strings.TrimSuffix(strings.TrimPrefix(t, wrapper), ">")]
		}
	}

	return false
}

func (m Module) buildScope() (scope, error) {
	s := scope{}

	types := inEach("types", m.Types, func(_ int, t Type) error {
		if !ident.MatchString(t.Name) {
			return refusal.At(fmt.Errorf("type %q is not a lower case identifier", t.Name), "name")
		}

		if s[t.Name] != nil {
			return refusal.At(fmt.Errorf("type %q is declared twice", t.Name), "name")
		}

		return s.add(t.Name, true).addRelations(t)
	})

	references := inEach("references", m.References, func(_ int, r Reference) error { return m.addReference(s, r) })
	extensions := inEach("extends", m.Extends, func(_ int, e Extension) error { return m.addExtension(s, e) })

	return s, errors.Join(types, references, extensions)
}

func (m Module) addReference(s scope, r Reference) error {
	if err := m.checkForeignModule(r.Module, "references"); err != nil {
		return err
	}

	return inEach("types", r.Types, func(_ int, t ReferencedType) error {
		if !ident.MatchString(t.Name) {
			return refusal.At(fmt.Errorf("references module %q: type %q is not a lower case identifier", r.Module, t.Name), "name")
		}

		if ts := s[t.Name]; ts != nil && ts.local {
			return refusal.At(fmt.Errorf("references module %q: type %q is declared in this module, a referenced type lives in another module", r.Module, t.Name), "name")
		}

		ts := s.add(t.Name, false)

		return inEach("relations", t.Relations, func(_ int, rel string) error {
			if !ident.MatchString(rel) {
				return fmt.Errorf("references module %q: type %q relation %q is not a lower case identifier", r.Module, t.Name, rel)
			}

			ts.relations[rel] = relationScope{}

			return nil
		})
	})
}

func (m Module) addExtension(s scope, e Extension) error {
	if err := m.checkForeignModule(e.Module, "extends"); err != nil {
		return err
	}

	return inEach("types", e.Types, func(_ int, t Type) error {
		if !ident.MatchString(t.Name) {
			return refusal.At(fmt.Errorf("extends module %q: type %q is not a lower case identifier", e.Module, t.Name), "name")
		}

		if ts := s[t.Name]; ts != nil && ts.local {
			return refusal.At(fmt.Errorf("extends module %q: type %q is declared in this module, an extended type lives in another module", e.Module, t.Name), "name")
		}

		if len(t.Relations) == 0 {
			return fmt.Errorf("extends module %q: type %q adds no relation, an extension adds at least one", e.Module, t.Name)
		}

		if err := s.add(t.Name, false).addRelations(t); err != nil {
			return fmt.Errorf("extends module %q: %w", e.Module, err)
		}

		return nil
	})
}

func (m Module) checkForeignModule(name, section string) error {
	if !ident.MatchString(name) {
		return refusal.At(fmt.Errorf("%s module %q is not a lower case identifier", section, name), "module")
	}

	if name == m.Name {
		return refusal.At(fmt.Errorf("%s module %q is this module, name another module", section, name), "module")
	}

	return nil
}

func (ts *typeScope) addRelations(t Type) error {
	return inEach("relations", t.Relations, func(_ int, r Relation) error {
		if !ident.MatchString(r.Name) {
			return refusal.At(fmt.Errorf("type %q relation %q is not a lower case identifier", t.Name, r.Name), "name")
		}

		if _, dup := ts.relations[r.Name]; dup && ts.local {
			return refusal.At(fmt.Errorf("type %q relation %q is declared twice", t.Name, r.Name), "name")
		}

		if _, dup := ts.relations[r.Name]; dup {
			return refusal.At(fmt.Errorf("type %q relation %q is already a relation of the referenced type, an extension adds new relations only", t.Name, r.Name), "name")
		}

		ts.relations[r.Name] = relationScope{subjectTypes: subjectTypes(r.Subjects), subjectsKnown: true}

		return nil
	})
}

func subjectTypes(subjects []string) []string {
	out := make([]string, 0, len(subjects))

	for _, s := range subjects {
		out = append(out, subjectType(s))
	}

	return out
}

func subjectType(subject string) string {
	name, _, _ := strings.Cut(subject, ":")
	name, _, _ = strings.Cut(name, "#")

	return name
}

func (m Module) validateRelations(s scope, t Type) error {
	conditions := m.conditionNames()

	return inEach("relations", t.Relations, func(_ int, r Relation) error {
		if len(r.Subjects) == 0 && strings.TrimSpace(r.Expression) == "" {
			return fmt.Errorf("type %q relation %q has neither subjects nor an expression, list the subject types it accepts or write the expression it is computed from", t.Name, r.Name)
		}

		if r.Condition != "" && len(r.Subjects) == 0 {
			return refusal.At(fmt.Errorf("type %q relation %q names condition %q but lists no subjects, a condition guards direct subjects", t.Name, r.Name, r.Condition), "condition")
		}

		mistakes := []error{inEach("subjects", r.Subjects, func(_ int, subject string) error { return validateSubject(s, subject) })}

		if r.Expression != "" {
			mistakes = append(mistakes, refusal.At(validateExpression(s, t.Name, r.Expression), "expression"))
		}

		if r.Condition != "" && !conditions[r.Condition] {
			mistakes = append(mistakes, refusal.At(fmt.Errorf("the relation names unknown condition %q, declare it under conditions", r.Condition), "condition"))
		}

		if err := errors.Join(mistakes...); err != nil {
			return fmt.Errorf("type %q relation %q: %w", t.Name, r.Name, err)
		}

		return nil
	})
}

func validateSubject(s scope, subject string) error {
	typeName, rest, hasRest := strings.Cut(subject, ":")
	typeName, relation, hasRelation := strings.Cut(typeName, "#")

	if hasRest && (rest != "*" || hasRelation) {
		return fmt.Errorf("subject %q is not a type, a wildcard type:* or a userset type#relation", subject)
	}

	if s[typeName] == nil || !ident.MatchString(typeName) {
		return fmt.Errorf("subject %q names unknown type %q, declare it under types or name its module under references", subject, typeName)
	}

	if !hasRelation {
		return nil
	}

	if !s.hasRelation(typeName, relation) {
		return fmt.Errorf("subject %q names unknown relation %q on type %q", subject, relation, typeName)
	}

	return nil
}

func validateExpression(s scope, typeName, text string) error {
	e, err := parseExpression(text)
	if err != nil {
		return fmt.Errorf("expression %q: %w", text, err)
	}

	return e.walk(func(t term) error {
		if t.tupleset == "" {
			if !s.hasRelation(typeName, t.relation) {
				return fmt.Errorf("expression %q names unknown relation %q on type %q", text, t.relation, typeName)
			}

			return nil
		}

		return validateTupleset(s, typeName, text, t)
	})
}

func validateTupleset(s scope, typeName, text string, t term) error {
	tupleset, known := s[typeName].relations[t.tupleset]
	if !known {
		return fmt.Errorf("expression %q names unknown relation %q on type %q", text, t.tupleset, typeName)
	}

	if !tupleset.subjectsKnown {
		return nil
	}

	if len(tupleset.subjectTypes) == 0 {
		return fmt.Errorf("expression %q reads %q from %q but %q is computed, a from relation lists direct subjects", text, t.relation, t.tupleset, t.tupleset)
	}

	for _, subject := range tupleset.subjectTypes {
		if s.hasRelation(subject, t.relation) {
			return nil
		}
	}

	return fmt.Errorf("expression %q reads %q from %q but no subject type of %q has relation %q", text, t.relation, t.tupleset, t.tupleset, t.relation)
}

func (m Module) validateVectors(s scope) error {
	conditions := m.conditionNames()
	seen := map[string]bool{}

	return inEach("vectors", m.Vectors, func(i int, c Case) error {
		if c.Name == "" {
			return fmt.Errorf("vector %d has no name, it names the generated test", i)
		}

		if seen[c.Name] {
			return refusal.At(fmt.Errorf("vector %q is declared twice", c.Name), "name")
		}

		seen[c.Name] = true

		if len(c.Checks) == 0 {
			return fmt.Errorf("vector %q has no checks, a case asserts at least one check", c.Name)
		}

		tuples := inEach("tuples", c.Tuples, func(_ int, t Tuple) error {
			if err := validateTupleShape(s, t.User, t.Relation, t.Object, true); err != nil {
				return fmt.Errorf("vector %q tuple: %w", c.Name, err)
			}

			if t.Condition != nil && !conditions[t.Condition.Name] {
				return refusal.At(fmt.Errorf("vector %q tuple names unknown condition %q, declare it under conditions", c.Name, t.Condition.Name), "condition", "name")
			}

			return nil
		})

		checks := inEach("checks", c.Checks, func(_ int, ch Check) error {
			if err := validateTupleShape(s, ch.User, ch.Relation, ch.Object, false); err != nil {
				return fmt.Errorf("vector %q check: %w", c.Name, err)
			}

			if ch.Expected == nil {
				return fmt.Errorf("vector %q check %s %s %s has no expected, write true or false", c.Name, ch.User, ch.Relation, ch.Object)
			}

			return nil
		})

		return errors.Join(tuples, checks)
	})
}

func validateTupleShape(s scope, user, relation, object string, wildcardAllowed bool) error {
	wrongUser := refusal.At(validateUser(s, user, wildcardAllowed), "user")

	objectType, objectId, ok := strings.Cut(object, ":")

	switch {
	case !ok || objectId == "" || strings.Contains(objectId, "#") || objectId == "*":
		return errors.Join(wrongUser, refusal.At(fmt.Errorf("object %q is not type:id", object), "object"))
	case s[objectType] == nil:
		return errors.Join(wrongUser, refusal.At(fmt.Errorf("object %q names unknown type %q", object, objectType), "object"))
	case !s.hasRelation(objectType, relation):
		return errors.Join(wrongUser, refusal.At(fmt.Errorf("relation %q is not a relation of type %q", relation, objectType), "relation"))
	default:
		return wrongUser
	}
}

func validateUser(s scope, user string, wildcardAllowed bool) error {
	userType, userId, ok := strings.Cut(user, ":")
	if !ok || userId == "" {
		return fmt.Errorf("user %q is not type:id, type:id#relation or type:*", user)
	}

	if userId == "*" && !wildcardAllowed {
		return fmt.Errorf("user %q is a wildcard, a check names one user", user)
	}

	if s[userType] == nil {
		return fmt.Errorf("user %q names unknown type %q", user, userType)
	}

	_, userRelation, hasRelation := strings.Cut(userId, "#")
	if hasRelation && !s.hasRelation(userType, userRelation) {
		return fmt.Errorf("user %q names unknown relation %q on type %q", user, userRelation, userType)
	}

	return nil
}
