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

package controllers_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/controllers"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yamltest"
)

func TestAMethodThatCanChangeTablesOfTwoDomainsIsRefusedWithBothDomainsAndTheirStores(t *testing.T) {
	twoDomains := yamltest.Change(t, program, "stores/PassStore/storage", "identity")
	refusals := func(methods ...string) string {
		lines := []string{}
		for _, method := range methods {
			lines = append(lines, `controller "Friend": the method `+method+" can change tables of the domains friendList with ChatStore and identity with PassStore. "+
				"A method runs in one transaction, and a transaction cannot span two databases. When these tables belong together, give their stores the same storage. When the tables belong to separate domains, split the controller")
		}

		return strings.Join(lines, "\n")
	}

	for name, test := range map[string]struct {
		document string
		reads    []string
		want     string
	}{
		"one domain":                   {document: program},
		"two domains":                  {document: twoDomains, want: refusals("accept", "dropOldRequests", "openChat", "watch")},
		"two methods that only read":   {document: twoDomains, reads: []string{"Friend.accept", "Friend.watch", "Note.openChat"}, want: refusals("dropOldRequests", "openChat")},
		"every method that only reads": {document: twoDomains, reads: []string{"Friend.accept", "Friend.dropOldRequests", "Friend.openChat", "Friend.watch"}},
	} {
		t.Run(name, func(t *testing.T) {
			spec, err := controllers.Parse([]byte(test.document))
			if err != nil {
				t.Fatal(err)
			}

			got := ""
			if err := spec.CheckTransactions(func(controller, method string) bool { return slices.Contains(test.reads, controller+"."+method) }); err != nil {
				got = err.Error()
			}

			if got != test.want {
				t.Errorf("got  %s\nwant %s", got, test.want)
			}
		})
	}
}
