package restrust_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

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

func depthSpec(patterns map[string]string) string {
	spec := strings.Builder{}
	spec.WriteString(`
openapi: 3.1.0
info:
  title: Depth API
  version: 1.0.0
paths:
  /depths:
    post:
      operationId: postDepths
      x-controller: depth
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Depths"
      responses:
        "204":
          description: Every pattern matched
        "422":
          description: Refused
components:
  schemas:
    Depths:
      type: object
      properties:
`)

	for _, form := range sortedForms() {
		if pattern, declared := patterns[form]; declared {
			fmt.Fprintf(&spec, "        %s:\n          type: string\n          pattern: '%s'\n", form, pattern)
		}
	}

	return spec.String()
}

func sortedForms() []string {
	return []string{"anchored", "choice", "classes", "counted", "group", "lazyChoice", "mixed", "named"}
}

const depthControllerImpl = `use crate::rest::controller::{DepthController, DepthControllerError, DepthControllerImpl};
use crate::rest::types::depths::Depths;

impl DepthController for DepthControllerImpl {
    fn post_depths(&self, _body: Depths) -> Result<(), DepthControllerError> {
        Ok(())
    }
}
`

const depthServerTest = `use std::sync::Arc;

use songe_players::rest::controller::{DepthControllerImpl, DepthControllerPorts};
use songe_players::rest::driver::http_driver::{HttpDriver, HttpDriverConfig};

#[tokio::test(flavor = "multi_thread")]
async fn every_pattern_at_the_deepest_level_compiles_and_answers() {
    let mut driver = HttpDriver::new(
        HttpDriverConfig {
            addr: "127.0.0.1:0".to_string(),
        },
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

func TestEveryPatternAtTheDeepestLevelCompilesInTheServer(t *testing.T) {
	t.Parallel()

	cargo, err := exec.LookPath("cargo")
	if err != nil {
		t.Fatalf("this test drives the generated server through cargo and cargo is not on PATH: %v", err)
	}

	patterns := map[string]string{}
	for _, form := range sortedForms() {
		patterns[form] = nested(form, deepestPattern-1)
	}

	patterns["mixed"] = "(" + nested("mixed", deepestPattern-2) + ")"

	for form, pattern := range patterns {
		if levels := strings.Count(pattern, "("); levels != deepestPattern {
			t.Fatalf("the form %s holds %d levels, the test needs %d", form, levels, deepestPattern)
		}
	}

	root := crateWithManifest(t, playerCrateManifest+layerFeatures)

	files, err := restrust.Generate([]byte(depthSpec(patterns)), restrust.Options{Service: "songe-players", SrcDir: root})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	forms, err := json.Marshal(sortedForms())
	if err != nil {
		t.Fatalf("naming the forms: %v", err)
	}

	content := map[string]string{
		"src/lib.rs": "pub mod rest;\n",
		"src/rest/controller/depth_controller.rs": depthControllerImpl,
		"tests/depth.rs": strings.Replace(depthServerTest, "@FORMS@", string(forms), 1),
	}

	for _, f := range files {
		if strings.HasSuffix(f.Path, ".rs") {
			content[filepath.Join("src", "rest", f.Path)] = f.Content
		}
	}

	for rel, text := range content {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("making %s: %v", filepath.Dir(p), err)
		}

		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatalf("writing %s: %v", p, err)
		}
	}

	runCargo(t, cargo, root, "test", "--test", "depth")
}

func TestAPatternWithMoreThanFiftyNestedGroupsIsRefusedByName(t *testing.T) {
	for _, form := range sortedForms() {
		for _, levels := range []int{deepestPattern + 1, 62, 251} {
			_, err := restrust.Parse([]byte(depthSpec(map[string]string{form: nested(form, levels)})))
			if err == nil || !strings.HasPrefix(err.Error(), `reading property "`+form+`" of schema "Depths": pattern `) || !strings.HasSuffix(err.Error(), "more than 50 nested groups, and the crate regex refuses a pattern that is nested too deeply") {
				t.Errorf("the form %s with %d levels was not refused: %v", form, levels, err)
			}
		}
	}
}

func TestAPatternWithManyGroupsSideBySideIsAccepted(t *testing.T) {
	if _, err := restrust.Parse([]byte(depthSpec(map[string]string{"group": strings.Repeat("(a)", 300) + `\(\([(]`}))); err != nil {
		t.Fatalf("a flat pattern was refused: %v", err)
	}
}

func TestTheDriverChecksTheLengthOfATextBeforeItsPattern(t *testing.T) {
	const bounds = "          minLength: 3\n          maxLength: 6\n"

	declared := strings.Replace(boundedSpec, bounds, bounds+"          pattern: \"^[a-z]+$\"\n", 1)
	if declared == boundedSpec {
		t.Fatal("the bounds of nickname were never found, the fixture moved")
	}

	files, err := restrust.Generate([]byte(declared), restrust.Options{Service: "songe-bounds", SrcDir: crateWithManifest(t, playerCrateManifest)})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	for _, f := range files {
		if f.Path != "driver/zz_generated_http_driver.rs" {
			continue
		}

		length := strings.Index(f.Content, `length_within("nickname"`)
		if pattern := strings.Index(f.Content, `matches_pattern("nickname"`); length < 0 || pattern < length {
			t.Errorf("the driver runs the pattern at %d and the length at %d", pattern, length)
		}

		return
	}

	t.Fatal("no http driver was generated")
}
