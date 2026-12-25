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

package reconcilers

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

func labelsOf(pattern string) string {
	return `reconcilers:
  - object: Website
    manages:
      - kind: labels
        owns:
          - pattern: '` + pattern + `'
`
}

func TestAPatternWithAMistakeGetsTheReasonAndTheRepair(t *testing.T) {
	for _, tc := range []struct{ pattern, reason, repair string }{
		{`example\.org`, "matches only a part of the label", `write ^example\.org$`},
		{`^tier\.example\.org/.+|zone\.example\.org/.+$`, "matches only a part of the label", `write ^(tier\.`},
		{`^tier.example\.org/.+$`, "a dot without a backslash", `write ^tier\.example\.org/.+$`},
		{`^.*$`, "which has no domain", "start with the domain"},
		{`^(example\.org/)?tier$`, "the label tier, which has no domain", ""},
		{`^.+/.+$`, "belongs to Kubernetes", ""},
		{`^app\.kubernetes\.io/name$`, "the label app.kubernetes.io/name, and this domain belongs to Kubernetes", ""},
		{`^k8s\.io/.+$`, "belongs to Kubernetes", ""},
		{`^.+\.org/.+$`, "in more than one domain", "one pattern for each domain"},
		{`^Example\.org/.+$`, "matches no label that Kubernetes accepts", "lower case"},
		{`^example\.org/a/b$`, "matches no label that Kubernetes accepts", ""},
		{`^example\.org/[a-z]{64}$`, "matches no label that Kubernetes accepts", ""},
		{`^(?=a)example$`, "a look ahead", "Go and Rust"},
		{`^example\.org/\u0061$`, "Go cannot read", "write the character itself"},
	} {
		_, findings := Check("controllers.yaml", []byte(labelsOf(tc.pattern)))
		if len(findings) != 1 || findings[0].Line != 6 || findings[0].Column != 22 ||
			!strings.Contains(findings[0].Reason, tc.reason) || !strings.Contains(findings[0].Repair, tc.repair) {
			t.Errorf("%s: %v", tc.pattern, findings)
		}
	}
}

func TestAGoodPatternHasNoFinding(t *testing.T) {
	for _, pattern := range []string{
		`^tier\.example\.org/.+$`,
		`^example\.org/default-website$`,
		`^(tier|zone)\.example\.org/.+$`,
		`^.+\.example\.org/.+$`,
		`^example\.org/[a-z.]+$`,
	} {
		if _, findings := Check("controllers.yaml", []byte(labelsOf(pattern))); len(findings) > 0 {
			t.Errorf("%s: %v", pattern, findings)
		}
	}
}

func TestAPatternThatAddsNoLabelIsRefused(t *testing.T) {
	for _, tc := range []struct{ first, second, want string }{
		{`^example\.org/.+$`, `^example\.org/.+$`, `controllers.yaml:7:22: ^example\.org/.+$ owns the same labels as the pattern in line 6. Repair: remove one of the two patterns`},
		{`^example\.org/(a|b)$`, `^example\.org/[ab]$`, "owns the same labels as the pattern in line 6"},
		{`^example\.org/.+$`, `^example\.org/tier$`, `controllers.yaml:7:22: ^example\.org/tier$ lies inside the pattern in line 6. Repair: remove this pattern, or make the other one smaller`},
		{`^example\.org/tier$`, `^example\.org/.+$`, `controllers.yaml:6:22: ^example\.org/tier$ lies inside the pattern in line 7`},
		{`^example\.org/tier$`, `^example\.org/zone$`, ""},
		{`^example\.org/a.*$`, `^example\.org/.*b$`, ""},
	} {
		_, findings := Check("controllers.yaml", []byte(labelsOf(tc.first)+"          - pattern: '"+tc.second+"'\n"))

		if tc.want == "" && len(findings) > 0 || tc.want != "" && (len(findings) != 1 || !strings.Contains(findings[0].String(), tc.want)) {
			t.Errorf("%s and %s: want %q, got %v", tc.first, tc.second, tc.want, findings)
		}
	}
}

func TestEveryMistakeOfTheDeclarationIsReported(t *testing.T) {
	const parking = `reconcilers:
  - name: Parking
    watches:
      - name: sensor
        type: Reading
    manages:
`

	const website = `reconcilers:
  - object: Website
    manages:
`

	for _, tc := range []struct{ document, reason string }{
		{"", "reconcilers is missing"},
		{"reconcilers:\n", "reconcilers needs a list"},
		{"reconcilers: []\n", "reconcilers needs a list"},
		{"reconcilers:\n  - Parking\n", "needs the keys object, name, watches, manages"},
		{"a: [\n", "the document is no YAML"},
		{website + "      - kind: object\n        apiVersion: v1\n        object: Pod\n---\na: b\n", "second document"},
		{"types:\n  Reading:\n    place: string\n" + parking + "      - kind: value\n        type: Display\n", "[]"},
		{"type:\n  Reading:\n    place: string\n" + parking + "      - kind: value\n        type: Display\n", "the key type is unknown here. Repair: use one of controllers, errors, login, reconcilers, settings, stores, types"},
		{website + "      - kind: object\n        kind: labels\n", "the key kind is written twice"},
		{"reconcilers:\n  - object: Website\n    manage: x\n", "the key manage is unknown here"},
		{"reconcilers:\n  - manages:\n      - kind: labels\n", "either object or name"},
		{"reconcilers:\n  - object: Website\n    name: Website\n    manages:\n      - kind: labels\n", "either object or name"},
		{"reconcilers:\n  - object: Website\n", "a reconciler needs manages"},
		{"reconcilers:\n  - object: Website\n    manages: labels\n", "manages needs a list"},
		{"reconcilers:\n  - object: website\n    manages:\n      - kind: object\n        apiVersion: v1\n        object: Pod\n", "website is no name of a Go type"},
		{"reconcilers:\n  - name: Parking\n    manages:\n      - kind: value\n        type: Display\n", "needs watches"},
		{"reconcilers:\n  - name: Parking\n    watches:\n      - name: sensor\n    manages:\n      - kind: value\n        type: Display\n", "an entry of watches needs name and type"},
		{"reconcilers:\n  - name: Parking\n    watches:\n      - name: Sensor\n        type: Reading\n    manages:\n      - kind: value\n        type: Display\n", "Sensor is no name of an input"},
		{"reconcilers:\n  - name: Parking\n    watches:\n      - name: log\n        type: Reading\n    manages:\n      - kind: value\n        type: Display\n", "the generated code already uses the name log"},
		{"reconcilers:\n  - name: Parking\n    watches:\n      - name: sensor\n        type: Reading\n      - name: sensor\n        type: Closure\n    manages:\n      - kind: value\n        type: Display\n", "watches holds sensor twice"},
		{strings.ReplaceAll(parking, "sensor", "parking") + "      - kind: value\n        type: Display\n", "controllers.yaml:4:15: the input parking has the name of its reconciler"},
		{website + "      - kind: object\n        apiVersion: v1\n        object: Namespace\n", "controllers.yaml:6:17: a Namespace stands outside of every namespace, and its owner stands inside of one. Repair: "},
		{website + "      - kind: object\n        apiVersion: rbac.authorization.k8s.io/v1\n        object: ClusterRole\n", "a ClusterRole stands outside of every namespace"},
		{parking + "      - kind: labels\n", "the kind labels does not fit here"},
		{parking + "      - kind: value\n", "the kind value needs type"},
		{parking + "      - kind: value\n        type: display\n", "display is no name of a Go type"},
		{parking + "      - kind: value\n        type: Display\n      - kind: value\n        type: Gate\n", "a reconciler with name manages one value"},
		{"reconcilers:\n  - object: Website\n    watches:\n      - name: sensor\n        type: Reading\n    manages:\n      - kind: object\n        apiVersion: v1\n        object: Pod\n", "needs no watches"},
		{website + "      - object: Pod\n", "an entry of manages needs kind"},
		{website + "      - kind: label\n", "the kind label is unknown"},
		{website + "      - kind: value\n        type: Display\n", "the kind value does not fit here"},
		{website + "      - kind: labels\n", "the kind labels needs owns"},
		{website + "      - kind: labels\n        owns:\n          - name: a\n", "the key name is unknown here"},
		{website + "      - kind: labels\n        type: Display\n", "the key type is unknown here"},
		{website + "      - kind: object\n        object: Pod\n", "needs apiVersion and object"},
		{website + "      - kind: object\n        apiVersion: example.com/v1\n        object: Pod\n", "example.com/v1 is no API version of Kubernetes itself"},
		{website + "      - kind: object\n        apiVersion: apps\n        object: Deployment\n", "apps is no API version of Kubernetes itself"},
		{website + "      - kind: object\n        apiVersion: v1\n        object: Pod\n      - kind: object\n        apiVersion: v1\n        object: Pod\n", "manages holds object Pod twice"},
		{website + "      - kind: object\n        apiVersion: v1\n        object: Pod\n  - object: Website\n    manages:\n      - kind: object\n        apiVersion: v1\n        object: Secret\n", "Website already has a reconciler in line 2"},
		{website + "      - kind: object\n        apiVersion: v1\n        object: Pod\n  - name: Parking\n    watches:\n      - name: sensor\n        type: Reading\n    manages:\n      - kind: value\n        type: Display\n", "either all reconcilers have object or all have name"},
	} {
		if _, findings := Check("controllers.yaml", []byte(tc.document)); !strings.Contains(fmt.Sprint(findings), tc.reason) {
			t.Errorf("want %q, got %v\n%s", tc.reason, findings, tc.document)
		}
	}
}

func TestTheExamplesOfTheGuideHaveNoFinding(t *testing.T) {
	guide, err := os.ReadFile("../../cmd/reconciler-go/docs/usage.md")
	if err != nil {
		t.Fatal(err)
	}

	examples := regexp.MustCompile("(?s)```yaml\n(reconcilers:.*?)```").FindAllStringSubmatch(string(guide), -1)
	if len(examples) != 2 {
		t.Fatalf("the guide has %d examples, want 2", len(examples))
	}

	for _, example := range examples {
		if _, findings := Check("controllers.yaml", []byte(example[1])); len(findings) > 0 {
			t.Errorf("%v\n%s", findings, example[1])
		}
	}
}

func TestAFindingStartsWithItsPlaceAndEndsWithTheRepair(t *testing.T) {
	_, findings := Check("controllers.yaml", []byte("reconcilers:\n  - object: Website\n    manage: x\n    manages:\n      - kind: object\n        apiVersion: v1\n        object: Pod\n"))
	want := "controllers.yaml:3:5: the key manage is unknown here. Repair: use one of object, name, watches, manages"

	if len(findings) != 1 || findings[0].String() != want {
		t.Fatalf("got %v, want %s", findings, want)
	}
}
