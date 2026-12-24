package restrust_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restrust"
)

const playerSpec = `
openapi: 3.1.0
info:
  title: Players API
  version: 1.0.0
paths:
  /players/{tag}:
    put:
      operationId: putPlayer
      x-controller: player
      parameters:
        - name: tag
          in: path
          required: true
          schema:
            type: string
            pattern: "^\\d{4}$"
        - name: lang
          in: query
          schema:
            type: string
            enum: [fr, en]
        - name: cursor
          in: query
          required: true
          schema:
            type: string
            minLength: 2
            maxLength: 4
            pattern: "^[a-z\u00e9]+$"
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Player"
      responses:
        "200":
          description: The player, unchanged
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Player"
        "422":
          description: Refused
components:
  schemas:
    Player:
      type: object
      required: [alias, homes]
      properties:
        alias:
          type: string
          pattern: "^[A-Za-z]+$"
        part:
          type: string
          pattern: "b.d"
        word:
          type: string
          pattern: "^\\w+$"
        blank:
          type: string
          pattern: "^\\s$"
        solid:
          type: string
          pattern: "^\\S+$"
        punctuation:
          type: string
          pattern: "^[\\w.\\-\\[\\]&~\"]{1,3}$"
        letters:
          type: string
          pattern: "^\\p{L}{1,1000}$"
        remark:
          type: [string, "null"]
          pattern: "^(?:yes|no)$"
          maxLength: 2
        labels:
          type: array
          items:
            type: [string, "null"]
            pattern: "^[a-z]+$"
        homes:
          type: array
          items:
            $ref: "#/components/schemas/Home"
        castle:
          $ref: "#/components/schemas/Home"
    Home:
      type: object
      required: [street]
      properties:
        street:
          type: string
          minLength: 2
          pattern: "^[A-Z]"
        kind:
          type: string
          enum: [house, tent]
`

const playerCrateManifest = `[workspace]

[package]
name = "songe-players"
version = "0.1.0"
edition = "2021"

[dependencies]
axum = "0.8"
regex = "1"
serde = { version = "1", features = ["derive"] }
serde_json = "1"
thiserror = "2"
tokio = { version = "1", features = ["full"] }

[dev-dependencies]
mockall = "0.15"
reqwest = { version = "0.13", default-features = false, features = ["json", "query"] }
`

const playerControllerImpl = `use crate::rest::controller::{PlayerController, PlayerControllerError, PlayerControllerImpl};
use crate::rest::types::player::Player;

impl PlayerController for PlayerControllerImpl {
    fn put_player(
        &self,
        _tag: &str,
        _lang: Option<String>,
        _cursor: &str,
        body: Player,
    ) -> Result<Player, PlayerControllerError> {
        Ok(body)
    }
}
`

const playerServerTest = `use std::sync::Arc;

use serde_json::{json, Value};
use songe_players::rest::controller::{PlayerControllerImpl, PlayerControllerPorts};
use songe_players::rest::driver::http_driver::{HttpDriver, HttpDriverConfig};

async fn serve() -> String {
    let mut driver = HttpDriver::new(
        HttpDriverConfig {
            addr: "127.0.0.1:0".to_string(),
        },
        Arc::new(PlayerControllerImpl::new(PlayerControllerPorts {})),
    );
    driver.bind().await.unwrap();

    let url = format!("http://127.0.0.1:{}", driver.local_port().unwrap());

    tokio::spawn(async move { driver.serve().await.unwrap() });

    url
}

async fn put(url: &str, query: &[(&str, &str)], body: &Value) -> (u16, Value) {
    let response = reqwest::Client::new()
        .put(url)
        .query(query)
        .json(body)
        .send()
        .await
        .unwrap();

    (response.status().as_u16(), response.json().await.unwrap())
}

fn player(property: &str, value: Value) -> Value {
    let mut body = json!({ "alias": "Songe", "homes": [] });
    body[property] = value;

    body
}

#[tokio::test(flavor = "multi_thread")]
async fn a_text_reaches_the_controller_only_when_its_pattern_matches() {
    let url = format!("{}/players/0042", serve().await);

    for (property, text, admitted) in [
        ("alias", "Songeur", true),
        ("alias", "Songe7", false),
        ("alias", "", false),
        ("alias", " Songe ", false),
        ("alias", "Songe\n", false),
        ("alias", "Rêveur", false),
        ("part", "a b-d c", true),
        ("part", "b\nd", false),
        ("part", "b\u{2028}d", false),
        ("word", "a_9", true),
        ("word", "é", false),
        ("blank", "\u{feff}", true),
        ("blank", "\u{a0}", true),
        ("blank", "\u{85}", false),
        ("solid", "\u{85}", true),
        ("solid", "a\u{3000}", false),
        ("punctuation", "[-]", true),
        ("punctuation", "&~\"", true),
        ("punctuation", "(!)", false),
        ("letters", "Rêveur", true),
        ("letters", "R2", false),
    ] {
        let body = player(property, json!(text));
        let (status, answer) = put(&url, &[("cursor", "ab")], &body).await;

        if admitted {
            assert_eq!((status, &answer), (200, &body), "{property} {text:?}");

            continue;
        }

        let message = answer["message"].as_str().unwrap();

        assert_eq!(status, 422, "{property} {text:?} answered {answer}");
        assert_eq!(answer["type"], "validation");
        assert!(message.starts_with(&format!("validating {property:?}: the value does not match the pattern ")), "{message}");
        assert!(text.trim().is_empty() || !message.contains(text), "{message}");
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_text_inside_an_object_or_a_list_is_checked_and_named_by_its_place() {
    let url = format!("{}/players/0042", serve().await);

    for (property, value, refused) in [
        ("remark", Value::Null, None),
        ("remark", json!("no"), None),
        ("remark", json!("yes"), Some("remark")),
        ("remark", json!("on"), Some("remark")),
        ("labels", json!(["a", null, "b"]), None),
        ("labels", json!(["a", null, "B"]), Some("labels[]")),
        ("homes", json!([{ "street": "Rue" }, { "street": "Rue", "kind": "tent" }]), None),
        ("homes", json!([{ "street": "Rue" }, { "street": "rue" }]), Some("homes[].street")),
        ("homes", json!([{ "street": "Rue", "kind": "car" }]), Some("homes[].kind")),
        ("castle", json!({ "street": "R" }), Some("castle.street")),
    ] {
        let body = player(property, value);
        let (status, answer) = put(&url, &[("cursor", "ab")], &body).await;

        match refused {
            None => assert_eq!((status, &answer), (200, &body)),
            Some(place) => {
                assert_eq!(status, 422, "{body} answered {answer}");
                assert!(
                    answer["message"].as_str().unwrap().starts_with(&format!("validating {place:?}: ")),
                    "{answer}"
                );
            }
        }
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_path_value_and_a_query_value_are_checked_like_a_property() {
    let url = serve().await;
    let body = player("alias", json!("Songe"));

    for (tag, lang, cursor, refused) in [
        ("0042", None, "ab", None),
        ("0042", Some("fr"), "éé", None),
        ("0042", None, "éééé", None),
        ("42", None, "ab", Some("tag")),
        ("0042%0A", None, "ab", Some("tag")),
        ("%D9%A1%D9%A1%D9%A1%D9%A1", None, "ab", Some("tag")),
        ("0042", Some("de"), "ab", Some("lang")),
        ("0042", Some(" fr "), "ab", Some("lang")),
        ("0042", None, "a", Some("cursor")),
        ("0042", None, "", Some("cursor")),
        ("0042", None, "abcde", Some("cursor")),
        ("0042", None, "a1", Some("cursor")),
    ] {
        let mut query = vec![("cursor", cursor)];
        query.extend(lang.map(|lang| ("lang", lang)));

        let (status, answer) = put(&format!("{url}/players/{tag}"), &query, &body).await;

        match refused {
            None => assert_eq!(status, 200, "{answer}"),
            Some(name) => {
                assert_eq!(status, 422, "{tag} {query:?} answered {answer}");
                assert!(
                    answer["message"].as_str().unwrap().starts_with(&format!("validating {name:?}: the value ")),
                    "{answer}"
                );
            }
        }
    }
}
`

func TestTheGeneratedServerChecksEveryDeclaredBoundOfARequestOverTheWire(t *testing.T) {
	t.Parallel()

	cargo, err := exec.LookPath("cargo")
	if err != nil {
		t.Fatalf("this test drives the generated server through cargo and cargo is not on PATH: %v", err)
	}

	root := crateWithManifest(t, playerCrateManifest+layerFeatures)

	files, err := restrust.Generate([]byte(playerSpec), restrust.Options{Service: "songe-players", SrcDir: root})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	content := map[string]string{
		"src/lib.rs": "pub mod rest;\n",
		"src/rest/controller/player_controller.rs": playerControllerImpl,
		"tests/server.rs":                          playerServerTest,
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

	runCargo(t, cargo, root, "clippy", "--all-targets", "--", "-D", "warnings")
	runCargo(t, cargo, root, "test", "--test", "server")
}

func TestEachPatternIsCompiledOnceForTheWholeServer(t *testing.T) {
	files, err := restrust.Generate([]byte(playerSpec), restrust.Options{Service: "songe-players", SrcDir: crateWithManifest(t, playerCrateManifest)})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	for _, f := range files {
		if f.Path != "driver/zz_generated_http_driver.rs" {
			continue
		}

		handlers := f.Content[strings.Index(f.Content, "async fn put_player("):]
		if strings.Contains(handlers, "Regex") {
			t.Errorf("a handler builds a regular expression:\n%s", handlers)
		}

		if got := strings.Count(f.Content, `"^[A-Z]")`); got != 1 {
			t.Errorf("the pattern of Home, which two properties carry, is compiled %d times", got)
		}

		return
	}

	t.Fatal("no http driver was generated")
}

func TestAPatternIsRefusedNamingTheCrateThatCargoTomlDoesNotDeclare(t *testing.T) {
	root := crateWithManifest(t, "[dependencies]\naxum = \"0.8\"\n")

	_, err := restrust.Generate([]byte(playerSpec), restrust.Options{Service: "songe-players", SrcDir: root})
	if want := "emitting the rest cell: the check of a pattern needs the crates regex, and " + filepath.Join(root, "Cargo.toml") + " names no regex under [dependencies]"; err == nil || err.Error() != want {
		t.Fatalf("wanted the refusal\n%s\ngot\n%v", want, err)
	}

	if _, err := restrust.Generate([]byte(playerSpec), restrust.Options{Service: "songe-players", Side: restrust.SideClient}); err != nil {
		t.Fatalf("a client checks no pattern and was refused: %v", err)
	}
}

func TestAPatternThatRustCannotRunLikeJavaScriptIsRefusedByNameAtGeneration(t *testing.T) {
	const declared = `          pattern: "^[A-Za-z]+$"` + "\n"

	for pattern, reason := range map[string]string{
		`^(?=a)`:       "a look ahead",
		`^(?!a)`:       "a look ahead",
		`(?<=a)b`:      "a look behind",
		`(?<!a)b`:      "a look behind",
		`(a)\1`:        "a back reference",
		`(?<n>a)\k<n>`: "a back reference",
		`\bword\b`:     "a word boundary",
		`\Bword`:       "a word boundary",
		`(?i:a)`:       "the group (?i",
		`[^\D]`:        `\D inside a character class`,
		`[]a]`:         "an empty character class",
		`[\d-z]`:       "a range that starts or ends with a set of characters",
		`[a`:           "a character class without its end",
		`a{,3}`:        `{ that starts no count, write \{`,
		`a}`:           `} that closes nothing, write \}`,
		`a]`:           `] that closes nothing, write \]`,
		`\p{Nope}`:     `\p{Nope}`,
		`\p{Cs}`:       `\p{Cs}, the surrogates`,
		`\cA`:          `the escape \c`,
		`\a`:           `the escape \a`,
		`\u{110000}`:   `the escape \u`,
		`\ud83d`:       `the escape \u`,
		`\x4`:          `the escape \x`,
		`a\`:           `a \ at its end`,
		`(a`:           "missing closing )",
		`a**`:          "invalid nested repetition operator",
		`a{1001}`:      "invalid repeat count",
	} {
		broken := strings.Replace(playerSpec, declared, "          pattern: '"+pattern+"'\n", 1)
		if broken == playerSpec {
			t.Fatal("the pattern of alias was never found, the fixture moved")
		}

		_, err := restrust.Parse([]byte(broken))
		if err == nil || !strings.HasPrefix(err.Error(), `reading property "alias" of schema "Player": pattern `) || !strings.Contains(err.Error(), reason) {
			t.Errorf("the pattern %s was not refused for %q: %v", pattern, reason, err)
		}
	}
}

func TestABoundThatNoCheckReachesIsRefusedByName(t *testing.T) {
	for _, tc := range []struct{ name, find, replace, want string }{
		{
			"an object without a name",
			"        castle:\n          $ref: \"#/components/schemas/Home\"\n",
			"        castle:\n          type: object\n          properties:\n            street:\n              type: string\n              pattern: \"^a$\"\n",
			`reading PUT /players/{tag}: the request body property "castle" declares pattern inside a schema without a name, and the engine checks only a named schema, move the schema to components.schemas`,
		},
		{
			"a choice",
			"        castle:\n          $ref: \"#/components/schemas/Home\"\n",
			"        castle:\n          anyOf:\n            - type: string\n              maxLength: 3\n            - type: \"null\"\n",
			`reading PUT /players/{tag}: the request body property "castle" declares maxLength inside a schema without a name, and the engine checks only a named schema, move the schema to components.schemas`,
		},
		{
			"an object with free keys",
			"        castle:\n          $ref: \"#/components/schemas/Home\"\n",
			"        castle:\n          type: object\n          additionalProperties:\n            type: string\n            enum: [a]\n",
			`reading PUT /players/{tag}: the request body property "castle" declares enum inside a schema without a name, and the engine checks only a named schema, move the schema to components.schemas`,
		},
		{
			"a schema that holds itself",
			"        kind:\n          type: string\n          enum: [house, tent]\n",
			"        kind:\n          type: string\n          enum: [house, tent]\n        annex:\n          $ref: \"#/components/schemas/Home\"\n",
			`reading PUT /players/{tag}: the request body property "castle.annex" holds schema "Home" inside "Home", and the engine checks no bound in a schema that holds itself`,
		},
		{
			"the items of a list without a name",
			"        castle:\n          $ref: \"#/components/schemas/Home\"\n",
			"        castle:\n          type: array\n          items:\n            anyOf:\n              - type: string\n                maxLength: 3\n              - type: \"null\"\n",
			`reading PUT /players/{tag}: the request body property "castle[]" declares maxLength inside a schema without a name, and the engine checks only a named schema, move the schema to components.schemas`,
		},
		{
			"a schema that holds itself and whose only bound stands on the items of a list",
			"        castle:\n          $ref: \"#/components/schemas/Home\"\n",
			"        castle:\n          $ref: \"#/components/schemas/Box\"\n    Box:\n      type: object\n      properties:\n        boxes:\n          type: array\n          items:\n            $ref: \"#/components/schemas/Box\"\n        marks:\n          type: array\n          items:\n            type: string\n            pattern: \"^a$\"\n",
			`reading PUT /players/{tag}: the request body property "castle.boxes[]" holds schema "Box" inside "Box", and the engine checks no bound in a schema that holds itself`,
		},
		{
			"allOf beside the type string",
			"        castle:\n          $ref: \"#/components/schemas/Home\"\n",
			"        castle:\n          type: string\n          allOf:\n            - pattern: \"^a$\"\n",
			`reading PUT /players/{tag}: the request body property "castle" declares pattern inside allOf, anyOf or oneOf beside a type, and the engine reads only the bound that stands beside the type, move the bound there`,
		},
		{
			"anyOf beside the type string of the items of a list",
			"        castle:\n          $ref: \"#/components/schemas/Home\"\n",
			"        castle:\n          type: array\n          items:\n            type: string\n            anyOf:\n              - pattern: \"^a$\"\n              - minLength: 2\n",
			`reading PUT /players/{tag}: the request body property "castle[]" declares pattern inside allOf, anyOf or oneOf beside a type, and the engine reads only the bound that stands beside the type, move the bound there`,
		},
		{
			"oneOf beside the type of a query parameter",
			"            type: string\n            enum: [fr, en]\n",
			"            type: string\n            oneOf:\n              - enum: [fr, en]\n",
			`reading PUT /players/{tag}: query parameter "lang" declares enum inside allOf, anyOf or oneOf beside a type, and the engine reads only the bound that stands beside the type, move the bound there`,
		},
		{
			"the free keys of a named schema",
			"    Home:\n      type: object\n",
			"    Home:\n      type: object\n      additionalProperties:\n        type: string\n        pattern: \"^a$\"\n",
			`reading PUT /players/{tag}: the request body holds schema "Home", which declares pattern below additionalProperties, allOf, anyOf or oneOf, and the engine checks only the properties of a schema, move the bound to a property`,
		},
		{
			"a request body made only of allOf",
			"    Player:\n      type: object\n",
			"    Player:\n      allOf:\n        - $ref: \"#/components/schemas/Name\"\n    Name:\n      type: object\n      properties:\n        name:\n          type: string\n          pattern: \"^a$\"\n    Former:\n      type: object\n",
			`reading PUT /players/{tag}: the request body holds schema "Player", which declares pattern below additionalProperties, allOf, anyOf or oneOf, and the engine checks only the properties of a schema, move the bound to a property`,
		},
		{
			"a request body made only of oneOf",
			"    Player:\n      type: object\n",
			"    Player:\n      oneOf:\n        - type: object\n          properties:\n            name:\n              type: string\n              minLength: 2\n    Former:\n      type: object\n",
			`reading PUT /players/{tag}: the request body holds schema "Player", which declares minLength below additionalProperties, allOf, anyOf or oneOf, and the engine checks only the properties of a schema, move the bound to a property`,
		},
		{
			"a pattern on an integer parameter",
			"            type: string\n            pattern: \"^\\\\d{4}$\"\n",
			"            type: integer\n            pattern: \"^\\\\d{4}$\"\n",
			`reading PUT /players/{tag}: path parameter "tag": pattern is declared on a property of type integer, a pattern bounds a string property only`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			broken := strings.Replace(playerSpec, tc.find, tc.replace, 1)
			if broken == playerSpec {
				t.Fatalf("%q was never found, the fixture moved", tc.find)
			}

			parseRefusal(t, broken, tc.want)
		})
	}
}

func TestASchemaThatHoldsItselfAndDeclaresNoBoundStillGenerates(t *testing.T) {
	recursive := strings.Replace(slipSpec, "    Place:\n      type: object\n      required: [name]\n      properties:\n", "    Place:\n      type: object\n      required: [name]\n      properties:\n        inside:\n          type: array\n          items:\n            $ref: \"#/components/schemas/Place\"\n", 1)
	if recursive == slipSpec {
		t.Fatal("the schema Place was never found, the fixture moved")
	}

	if _, err := restrust.Generate([]byte(recursive), restrust.Options{Service: "songe-slips"}); err != nil {
		t.Fatalf("generating: %v", err)
	}
}
