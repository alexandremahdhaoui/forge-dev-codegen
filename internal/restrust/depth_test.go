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

package restrust_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restrust"
)

const deepestPattern = 50

var nestings = map[string][2]string{
	"group":      {"(", ")"},
	"choice":     {"(b..|c", ")*"},
	"lazyChoice": {"(?:b[^x]|c", ")*?"},
	"named":      {"(?<n>b|", ")+"},
	"anchored":   {"(^b|", "$|a)?"},
	"classes":    {`([^\s\d]b|`, `[\w.\-]?)*`},
	"counted":    {"(b|", "){1}"},
	"mixed":      {"(b{2}|(?:c|", ")+)*"},
}

func nested(form string, levels int) string {
	opening, closing := nestings[form][0], nestings[form][1]
	groups := strings.Count(opening, "(")

	return strings.Repeat(opening, levels/groups) + `(?:b|a[a-z.\-]{0,2}?)` + strings.Repeat(closing, levels/groups)
}

func depthDocument(patterns map[string]string) string {
	document := strings.Builder{}
	document.WriteString(`openapi: 3.1.0
info: { title: Depth API, version: 1.0.0 }
paths:
  /depths:
    post:
      operationId: checkDepths
      requestBody:
        content:
          application/json:
            schema: { $ref: "#/components/schemas/Depths" }
      responses:
        "204": { description: Every pattern matched }
        "422": { description: Refused }
components:
  schemas:
    Depths:
      type: object
      properties:
`)

	for _, form := range slices.Sorted(maps.Keys(patterns)) {
		fmt.Fprintf(&document, "        %s:\n          type: string\n          pattern: '%s'\n", form, patterns[form])
	}

	return document.String()
}

const depthController = `use crate::controller::{ControllerError, DepthController, DepthControllerImpl};
use crate::types::depths::Depths;

impl DepthController for DepthControllerImpl {
    fn check(&self, input: Depths) -> Result<Depths, ControllerError> {
        Ok(input)
    }
}
`

const depthTest = `#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

use std::sync::Arc;

use players::controller::{DepthControllerImpl, DepthControllerPorts};
use players::driver::depth::{HttpDriver, HttpDriverConfig};

#[tokio::test(flavor = "multi_thread")]
async fn every_pattern_at_the_deepest_level_compiles_and_answers() {
    let mut driver = HttpDriver::new(
        HttpDriverConfig::default(),
        Arc::new(DepthControllerImpl::new(DepthControllerPorts {})),
    );
    driver.bind().await.unwrap();
    let url = format!("http://127.0.0.1:{}/depths", driver.local_port().unwrap());
    tokio::spawn(async move { driver.serve().await.unwrap() });

    for form in serde_json::from_str::<Vec<String>>(r#"@FORMS@"#).unwrap() {
        let answer = reqwest::Client::new()
            .post(&url)
            .json(&serde_json::json!({ form.as_str(): "a" }))
            .send()
            .await;

        assert_eq!(answer.expect(&form).status().as_u16(), 204, "{form}");
    }
}
`

func addTheDeepestPatterns(t *testing.T, root string) {
	t.Helper()

	patterns := map[string]string{}
	fields := make([]string, 0, len(nestings))

	for _, form := range slices.Sorted(maps.Keys(nestings)) {
		patterns[form] = nested(form, deepestPattern-1)
		fields = append(fields, form+": { optional: string }")
	}

	patterns["mixed"] = "(" + nested("mixed", deepestPattern-2) + ")"

	for form, pattern := range patterns {
		if levels := strings.Count(pattern, "("); levels != deepestPattern {
			t.Fatalf("the form %s holds %d levels, the test needs %d", form, levels, deepestPattern)
		}
	}

	forms, err := json.Marshal(slices.Sorted(maps.Keys(nestings)))
	if err != nil {
		t.Fatal(err)
	}

	programtest.Change(t, root, callsFile, "types:\n", "types:\n  Depths: { "+strings.Join(fields, ", ")+" }\n")
	programtest.Change(t, root, callsFile, "controllers:\n", "controllers:\n  Depth: { methods: { check: { input: Depths, answer: Depths } } }\n")
	programtest.Change(t, root, "forge-dev.yaml", "cells: [", "cells: [driver/depth, ")
	programtest.Change(t, root, "wiring.yaml", "drivers:\n", "drivers:\n  depth: { enabled: true }\n")
	programtest.Write(t, root, "api/depth.v1.yaml", depthDocument(patterns))
	programtest.Write(t, root, "src/driver/depth/forge-dev.yaml", "name: players\nkind: rest\nopenapi: { specPath: ../../../api/depth.v1.yaml }\nlayout: { calls: { checkDepths: { method: Depth.check } } }\n")
	programtest.Write(t, root, "src/controller/depth_controller.rs", depthController)
	programtest.Write(t, root, "tests/depth.rs", strings.Replace(depthTest, "@FORMS@", string(forms), 1))
}

func TestAPatternWithMoreThanFiftyNestedGroupsIsRefusedByName(t *testing.T) {
	for form := range nestings {
		for _, levels := range []int{deepestPattern + 1, 62, 251} {
			_, err := restrust.Parse([]byte(depthDocument(map[string]string{form: nested(form, levels)})))
			if err == nil || !strings.HasPrefix(err.Error(), `reading property "`+form+`" of schema "Depths": pattern `) || !strings.HasSuffix(err.Error(), "more than 50 nested groups, and the crate regex refuses a pattern that is nested too deeply") {
				t.Errorf("the form %s with %d levels was not refused: %v", form, levels, err)
			}
		}
	}
}

func TestAPatternWithManyGroupsSideBySideIsAccepted(t *testing.T) {
	if _, err := restrust.Parse([]byte(depthDocument(map[string]string{"group": strings.Repeat("(a)", 300) + `\(\([(]`}))); err != nil {
		t.Fatalf("a flat pattern was refused: %v", err)
	}
}
