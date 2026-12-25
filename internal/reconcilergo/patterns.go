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

package reconcilergo

import (
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/labelkeys"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restrust"
)

const (
	withoutDomain    = `^[^/]*$`
	kubernetesDomain = `^([^/]*\.)?(kubernetes|k8s)\.io/.*$`
	simplerPattern   = "write a simpler pattern"
)

type patternCheck struct {
	*checker
	node  *yaml.Node
	text  string
	whole *labelkeys.Keys
}

func (c *checker) checkPattern(n *yaml.Node) (check patternCheck, right bool) {
	portable, err := restrust.ParsePattern(n.Value)
	if err != nil {
		c.report(n, err.Error(), "use only what Go and Rust read in the same way")
		return check, false
	}

	if _, err := regexp.Compile(n.Value); err != nil {
		c.report(n, "Go cannot read "+n.Value, "write the character itself instead of its code")
		return check, false
	}

	if escaped := escapeDots(n.Value); escaped != n.Value {
		c.report(n, "a dot without a backslash matches every character in "+n.Value, "write "+escaped)
		return check, false
	}

	expression := portable.Portable.String()

	whole, wholeErr := labelkeys.Matching("^(?:" + expression + ")$")
	part, partErr := labelkeys.Matching("^(?s:.*)(?:" + expression + ")(?s:.*)$")

	if wholeErr != nil || partErr != nil {
		c.report(n, n.Value+" cannot be decided", simplerPattern)
		return check, false
	}

	check = patternCheck{checker: c, node: n, text: n.Value, whole: whole}

	return check, check.refuse(part, nil, whole, "%s matches only a part of the label %s", "write "+anchored(n.Value)) &&
		check.needsALabel(whole) &&
		check.refuse(whole, known(withoutDomain), nil, "%s owns the label %s, which has no domain", `start with the domain of your API group, for example ^example\.org/`) &&
		check.refuse(whole, known(kubernetesDomain), nil, "%s owns the label %s, and this domain belongs to Kubernetes", "use the domain of your own API group") &&
		check.hasOneDomain(whole)
}

func (c patternCheck) addsLabelsTo(earlier []patternCheck) bool {
	for _, other := range earlier {
		_, more, decided := c.example(c.whole, nil, other.whole)
		_, less, alsoDecided := c.example(other.whole, nil, c.whole)

		switch {
		case !decided || !alsoDecided:
			return false
		case !more && !less:
			c.report(c.node, fmt.Sprintf("%s owns the same labels as the pattern in line %d", c.text, other.node.Line), "remove one of the two patterns")
			return false
		case !more:
			c.reportInside(other)
			return false
		case !less:
			other.reportInside(c)
			return false
		}
	}

	return true
}

func (c patternCheck) reportInside(larger patternCheck) {
	c.report(c.node, fmt.Sprintf("%s lies inside the pattern in line %d", c.text, larger.node.Line), "remove this pattern, or make the other one smaller")
}

func known(expression string) *labelkeys.Keys {
	keys, err := labelkeys.Matching(expression)
	if err != nil {
		panic(err)
	}

	return keys
}

func (c patternCheck) example(in, alsoIn, notIn *labelkeys.Keys) (label string, found, decided bool) {
	label, found, err := labelkeys.Example(in, alsoIn, notIn)
	if err != nil {
		c.report(c.node, fmt.Sprintf("%s: %v", c.text, err), simplerPattern)
	}

	return label, found, err == nil
}

func (c patternCheck) refuse(in, alsoIn, notIn *labelkeys.Keys, reason, repair string) bool {
	label, found, decided := c.example(in, alsoIn, notIn)
	if found {
		c.report(c.node, fmt.Sprintf(reason, c.text, label), repair)
	}

	return decided && !found
}

func (c patternCheck) needsALabel(whole *labelkeys.Keys) bool {
	_, found, decided := c.example(whole, nil, nil)
	if decided && !found {
		c.report(c.node, c.text+" matches no label that Kubernetes accepts", "write the domain in lower case, then one slash, then a name of at most 63 characters")
	}

	return found
}

func (c patternCheck) hasOneDomain(whole *labelkeys.Keys) bool {
	first, _, _ := c.example(whole, nil, nil)
	parts := strings.Split(labelkeys.Domain(first), ".")
	domain := strings.Join(parts[max(0, len(parts)-2):], ".")
	inside := known(`^([^/]*\.)?` + strings.ReplaceAll(domain, ".", `\.`) + `/.*$`)

	return c.refuse(whole, nil, inside, "%s owns labels in more than one domain, for example "+first+" and %s", "write one pattern for each domain")
}

func anchored(pattern string) string {
	bare := strings.TrimSuffix(strings.TrimPrefix(pattern, "^"), "$")
	if strings.Contains(bare, "|") {
		return "^(" + strings.NewReplacer("^", "", "$", "").Replace(bare) + ")$"
	}

	return "^" + bare + "$"
}

func escapeDots(pattern string) string {
	var out strings.Builder

	class := false

	for i := 0; i < len(pattern); i++ {
		switch letter := pattern[i]; {
		case letter == '\\' && i+1 < len(pattern):
			out.WriteByte(letter)

			i++
		case letter == '[':
			class = true
		case letter == ']':
			class = false
		case letter == '.' && !class && (i+1 == len(pattern) || !strings.ContainsRune("+*{", rune(pattern[i+1]))):
			out.WriteByte('\\')
		}

		out.WriteByte(pattern[i])
	}

	return out.String()
}
