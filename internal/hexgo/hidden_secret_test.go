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

package hexgo_test

import (
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const hiddenSecretTest = `package clidriver

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"example.org/desk/internal/util/texts"
)

func TestAScreenHidesEveryFormOfASecret(t *testing.T) {
	const shown = "raw hidden, quoted \"hidden\", escaped hidden, declared hidden, printable hidden, trimmed hidden"

	for _, secret := range []string{
		"plain-secret",
		"ab\"cd\nef\"gh\nij",
		"a\\bcd\ne\\fgh\nxy",
		"abc\"de\u202efg12",
		"abc\"de\u061cf\u200bg12",
		"\"\\\"\n\\\\\"\t'",
		"ab\"cd\x01ef\"gh",
		"secret-with-a-line-end\n",
	} {
		err := fmt.Errorf("raw %s, quoted %q, escaped %s, declared %s, printable %s, trimmed %s",
			secret, secret, texts.Escape(secret), texts.WithQuotes(secret), texts.Printable(secret), strings.TrimSpace(secret))

		if got := NewScreen(true, secret).Explain(err).Error(); got != shown {
			t.Errorf("the secret %q gives\n%s\nwant\n%s", secret, got, shown)
		}
	}

	const twoLines = "first-line-of-it\nab"
	if got := NewScreen(true, twoLines).Explain(errors.New("only first-line-of-it")).Error(); got != "only hidden" {
		t.Errorf("one line of a secret gives %s", got)
	}
}
`

func TestAGoProgramHidesEveryFormOfASecret(t *testing.T) {
	t.Parallel()

	root, _ := buildProgram(t, desk)
	programtest.Write(t, root, "internal/driver/clidriver/screen_test.go", hiddenSecretTest)
	goprogramtest.Go(t, root, "test", "./internal/driver/clidriver")
}
