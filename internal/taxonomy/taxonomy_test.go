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

package taxonomy_test

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/taxonomy"
)

func TestEveryMemberCarriesARestStatusAGrpcCodeAndAClientDisplay(t *testing.T) {
	for _, m := range taxonomy.All("greeting") {
		if m.RestStatusExpr == "" {
			t.Errorf("member %s carries no rest status expression", m.Variant)
		}

		if m.GrpcCode == "" {
			t.Errorf("member %s carries no grpc code", m.Variant)
		}

		if m.ClientDisplay() == "" {
			t.Errorf("member %s names wire type %q and reads no client display", m.Variant, m.Wire)
		}

		if len(m.Fields) == 0 {
			t.Errorf("member %s declares no field, a vector cannot spell it", m.Variant)
		}
	}
}

func TestEveryTaxonomyMemberOwnsADistinctGrpcCodeSoTheClientDecodeIsTheInverseOfTheDriver(t *testing.T) {
	want := map[string]string{
		"Runtime":        "Internal",
		"Authentication": "Unauthenticated",
		"Authorization":  "PermissionDenied",
		"NotFound":       "NotFound",
		"Invalid":        "InvalidArgument",
		"Semantic":       "FailedPrecondition",
		"RateLimited":    "ResourceExhausted",
		"Unavailable":    "Unavailable",
		"NotImplemented": "Unimplemented",
	}

	members := taxonomy.All("greeting")
	if len(members) != len(want) {
		t.Fatalf("the taxonomy holds %d members, the code table pins %d", len(members), len(want))
	}

	owner := map[string]string{}

	for _, m := range members {
		if code, ok := want[m.Variant]; !ok || code != m.GrpcCode {
			t.Errorf("member %s maps to tonic::Code::%s, the code table pins %q", m.Variant, m.GrpcCode, code)
		}

		if other, taken := owner[m.GrpcCode]; taken {
			t.Errorf("members %s and %s both map to tonic::Code::%s, the client cannot decode one of them back", other, m.Variant, m.GrpcCode)
		}

		owner[m.GrpcCode] = m.Variant
	}
}

func TestTheOwnerFillsTheNotFoundDisplayAndNoOtherSlotRemains(t *testing.T) {
	for _, m := range taxonomy.All("greeting") {
		if strings.Contains(m.Display, taxonomy.OwnerSlot) {
			t.Errorf("member %s still carries the owner slot in %q", m.Variant, m.Display)
		}
	}

	for _, m := range taxonomy.Detailed("greeting") {
		if m.Variant != "NotFound" {
			continue
		}

		if want := "finding greeting {id:?}: not found"; m.Display != want {
			t.Fatalf("NotFound reads %q, want %q", m.Display, want)
		}

		return
	}

	t.Fatal("NotFound is a member")
}

func TestByVariantAnswersEveryMemberAndRefusesANameNobodyDeclares(t *testing.T) {
	for _, m := range taxonomy.All("greeting") {
		if _, ok := taxonomy.ByVariant(m.Variant); !ok {
			t.Errorf("ByVariant does not answer %q and All lists it", m.Variant)
		}
	}

	if _, ok := taxonomy.ByVariant("Bogus"); ok {
		t.Fatal("ByVariant answered a member nobody declares")
	}
}

func TestEveryRestStatusBelongsToOneMemberAndInvalidLeavesItsStatusToTheOperation(t *testing.T) {
	owners := map[int]string{}

	for _, m := range taxonomy.All("greeting") {
		if earlier, taken := owners[m.RestStatus]; taken {
			t.Errorf("status %d belongs to %s and to %s", m.RestStatus, earlier, m.Variant)
		}

		owners[m.RestStatus] = m.Variant
	}

	if taxonomy.Invalid().RestStatus != 0 {
		t.Fatal("Invalid reads the status the operation declares, never a fixed one")
	}
}

func TestTheLiteralPutsTheSubjectInTheFirstFieldAndTheFillerInTheRest(t *testing.T) {
	tests := []struct {
		variant string
		want    string
	}{
		{
			variant: "NotFound",
			want:    `GreetingControllerError::NotFound { id: "g1".to_string() }`,
		},
		{
			variant: "Invalid",
			want:    `GreetingControllerError::Invalid { field: "g1".to_string(), reason: "filler".to_string() }`,
		},
		{
			variant: "RateLimited",
			want:    `GreetingControllerError::RateLimited { subject: "g1".to_string(), reason: "filler".to_string() }`,
		},
	}

	for _, tc := range tests {
		m, ok := taxonomy.ByVariant(tc.variant)
		if !ok {
			t.Fatalf("%s is a member", tc.variant)
		}

		if got := m.Literal("GreetingControllerError", "g1", "filler"); got != tc.want {
			t.Errorf("the literal reads %q, want %q", got, tc.want)
		}
	}
}

func TestTheRestStatusListNamesEveryDetailedMemberOnce(t *testing.T) {
	list := taxonomy.RestStatusList()

	for _, name := range taxonomy.DetailedVariantNames() {
		if !strings.Contains(list, name) {
			t.Errorf("the refusal list lacks %s, an author cannot learn the status it answers", name)
		}
	}

	if strings.Contains(list, "Runtime") {
		t.Fatal("a controller never answers Runtime by name, the port arms carry it")
	}
}
