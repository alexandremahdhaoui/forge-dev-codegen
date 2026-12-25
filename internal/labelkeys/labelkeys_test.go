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

package labelkeys

import (
	"errors"
	"math/rand"
	"regexp"
	"strings"
	"testing"
)

var (
	namePart     = regexp.MustCompile(`^([A-Za-z0-9][-A-Za-z0-9_.]*)?[A-Za-z0-9]$`)
	dnsSubdomain = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)
)

func isLabelKey(key string) bool {
	parts := strings.Split(key, "/")
	name := parts[len(parts)-1]

	if len(parts) > 2 || len(name) > 63 || !namePart.MatchString(name) {
		return false
	}

	return len(parts) == 1 || len(parts[0]) <= 253 && dnsSubdomain.MatchString(parts[0])
}

func randomText(r *rand.Rand, parts []string) string {
	var out strings.Builder
	for range r.Intn(6) + 1 {
		out.WriteString(parts[r.Intn(len(parts))])
	}

	return out.String()
}

func accepts(t *testing.T, k *Keys, key string) bool {
	t.Helper()

	at := int32(0)

	for _, letter := range key {
		next, err := k.step(at, strings.IndexRune(letters, letter))
		if err != nil {
			t.Fatal(err)
		}

		at = next
	}

	return k.states[at].accepted
}

func matching(t *testing.T, expression string) *Keys {
	t.Helper()

	k, err := Matching(expression)
	if err != nil {
		t.Fatal(err)
	}

	return k
}

func TestTheAutomatonAgreesWithRegexpAndWithTheRulesOfALabelKey(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	pieces := []string{"a", "b", "/", `\.`, ".", "x.y", "-", "A", "(a|b)", "a+", "[ab]*", "b?", "(a/|b)", "^", "$", "a{2,3}", "|", ".+"}
	keys := []string{"a", "b", "/", ".", "-", "A", "ab", "x.y", "a/b", "_"}
	valid := matching(t, validKey)
	matches := 0

	for range 1000 {
		expression := "^(?:" + randomText(r, pieces) + ")$"

		compiled, err := regexp.Compile(expression)
		if err != nil {
			continue
		}

		k := matching(t, expression)

		for range 60 {
			key := randomText(r, keys)
			if got := accepts(t, k, key); got != compiled.MatchString(key) {
				t.Fatalf("%q on %q: the automaton says %v", expression, key, got)
			}

			if got := accepts(t, valid, key); got != isLabelKey(key) {
				t.Fatalf("the label key %q: the automaton says %v", key, got)
			}

			if compiled.MatchString(key) {
				matches++
			}
		}

		example, found, err := Example(k, nil, nil)
		if err != nil {
			t.Fatalf("%q: %v", expression, err)
		}

		if found && (!compiled.MatchString(example) || !isLabelKey(example)) {
			t.Fatalf("%q has the wrong example %q", expression, example)
		}
	}

	if matches < 100 {
		t.Fatalf("only %d keys matched, so the comparison proves little", matches)
	}
}

func TestTheLengthLimitsOfALabelKeyDecideToo(t *testing.T) {
	for expression, want := range map[string]bool{
		`^a{63}$`:                  true,
		`^a{64}$`:                  false,
		`^a\.b/a{63}$`:             true,
		`^a\.b/a{64}$`:             false,
		`^(a{100}\.){2}a{51}/x$`:   true,
		`^(a{100}\.){2}a{52}/x$`:   false,
		`^Website\.example\.org/x`: false,
	} {
		example, found, err := Example(matching(t, expression), nil, nil)
		if err != nil || found != want || found && !isLabelKey(example) {
			t.Errorf("%s: %q %v %v", expression, example, found, err)
		}
	}
}

func TestAPatternThatIsTooLargeIsReported(t *testing.T) {
	large := matching(t, `^x\.y/(a|b)*a(a|b){20}$`)
	every := matching(t, `^x\.y/(a|b)*$`)

	if _, _, err := Example(large, nil, every); !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
}
