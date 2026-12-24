package restrust_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restrust"
)

const slipSpec = `
openapi: 3.1.0
info:
  title: Slips API
  version: 1.0.0
paths:
  /slips/{id}:
    post:
      operationId: echoSlip
      x-controller: slip
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
        - name: lang
          in: query
          schema:
            type: [string, "null"]
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Slip"
      responses:
        "200":
          description: The slip, unchanged
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Slip"
        "422":
          description: Refused
components:
  schemas:
    Slip:
      type: object
      required: [text, pinned, mood, count, tags, place]
      properties:
        text:
          type: string
        pinned:
          type: [string, "null"]
          minLength: 2
        mood:
          type: [string, "null"]
          enum: [calm, null]
        count:
          type: ["null", integer]
        tags:
          type: array
          items:
            type: [string, "null"]
        place:
          $ref: "#/components/schemas/Place"
          nullable: true
        nickname:
          type: string
        remark:
          type: string
          nullable: true
          minLength: 2
        extra: {}
        choice:
          anyOf:
            - type: string
            - type: "null"
    Place:
      type: object
      required: [name]
      properties:
        name:
          type: string
`

func TestANullablePropertyIsAnOptionAndANullableOptionalPropertyKeepsNullApartFromAbsent(t *testing.T) {
	files := map[string]string{}

	generated, err := restrust.Generate([]byte(slipSpec), restrust.Options{Service: "songe-slips", Side: restrust.SideBoth})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	for _, f := range generated {
		files[f.Path] = f.Content
	}

	const required = "    #[serde(deserialize_with = \"serde::Deserialize::deserialize\")]\n"

	wantIn(t, files, "types/zz_generated_slip.rs",
		"    pub text: String,\n",
		required+"    pub pinned: Option<String>,\n",
		required+"    pub mood: Option<String>,\n",
		required+"    pub count: Option<i64>,\n",
		"    pub tags: Vec<Option<String>>,\n",
		required+"    pub place: Option<super::place::Place>,\n",
		"    #[serde(default, skip_serializing_if = \"Option::is_none\")]\n    pub nickname: Option<String>,\n",
		"    #[serde(default, skip_serializing_if = \"Option::is_none\", deserialize_with = \"present\")]\n    pub remark: Option<Option<String>>,\n",
		"    #[serde(default, skip_serializing_if = \"Option::is_none\", deserialize_with = \"present\")]\n    pub extra: Option<serde_json::Value>,\n",
		"    #[serde(default, skip_serializing_if = \"Option::is_none\", deserialize_with = \"present\")]\n    pub choice: Option<serde_json::Value>,\n",
	)

	for _, wire := range []string{"driver/zz_generated_wire.rs", "adapter/zz_generated_wire.rs"} {
		wantIn(t, files, wire,
			required+"    pub pinned: Option<String>,\n",
			required+"    pub place: Option<PlaceWire>,\n",
			"    pub remark: Option<Option<String>>,\n",
		)
	}

	if strings.Contains(files["types/zz_generated_place.rs"], "fn present") {
		t.Error("a type with no nullable optional property carries the function present")
	}
}

func TestANullIsRefusedByNameWhereNoValueCanBeNull(t *testing.T) {
	for _, tc := range []struct{ name, find, replace, want string }{
		{
			"a path parameter",
			"          required: true\n          schema:\n            type: string\n",
			"          required: true\n          schema:\n            type: [string, \"null\"]\n",
			`reading POST /slips/{id}: path parameter "id" allows null, a url cannot carry null`,
		},
		{
			"a required query parameter",
			"          in: query\n",
			"          in: query\n          required: true\n",
			`reading POST /slips/{id}: required query parameter "lang" allows null, a url cannot carry null, remove required and leave the parameter out instead`,
		},
		{
			"an enum that does not list null",
			"enum: [calm, null]", "enum: [calm]",
			`reading property "mood" of schema "Slip": the type allows null and enum does not list null, add null to enum or remove it from the type`,
		},
		{
			"an enum that lists only null",
			"enum: [calm, null]", "enum: [null]",
			`reading property "mood" of schema "Slip": enum is an empty list, an enum lists at least one value a request may carry`,
		},
		{
			"a schema that becomes a type",
			"    Place:\n      type: object\n", "    Place:\n      type: [object, \"null\"]\n",
			`reading schema "Place": a type is never null, allow null on the property that uses the type`,
		},
		{
			"a type list with two types",
			"          type: [\"null\", integer]\n", "          type: [\"null\", integer, string]\n",
			`reading property "count" of schema "Slip": type lists integer and string, a property holds one type and null`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			broken := strings.Replace(slipSpec, tc.find, tc.replace, 1)
			if broken == slipSpec {
				t.Fatalf("%q was never found, the fixture moved", tc.find)
			}

			parseRefusal(t, broken, tc.want)
		})
	}
}

func TestAStoreKeyThatAllowsNullIsRefusedByName(t *testing.T) {
	broken := strings.Replace(slipSpec, "    Slip:\n      type: object\n", "    Slip:\n      type: object\n      x-store:\n        key: pinned\n        lookups: []\n        adapters: [memory]\n", 1)

	parseRefusal(t, broken, `reading schema "Slip": the x-store key names property "pinned", which must be a required string property`)
}

func TestAnEventPropertyWithAnotherNullRuleThanItsStoredRecordIsRefusedByName(t *testing.T) {
	const event = "    GreetingEvent:\n      type: object\n      required: [id, count]\n      properties:\n        id:\n          type: string\n        count:\n          type: integer\n"

	broken := strings.Replace(guardedSpec, event, strings.Replace(event, "type: integer", "type: [integer, \"null\"]", 1), 1)
	if broken == guardedSpec {
		t.Fatal("the event schema was never found, the fixture moved")
	}

	_, err := restrust.Parse([]byte(broken))
	if err == nil || !strings.Contains(err.Error(), `the stream carries "GreetingEvent" whose property "count" may be absent or null in only one of "GreetingEvent" and "Greeting"`) {
		t.Fatalf("the two rules for null were not refused by name: %v", err)
	}
}

const slipCrateManifest = `[workspace]

[package]
name = "songe-slips"
version = "0.1.0"
edition = "2021"

[dependencies]
axum = "0.8"
reqwest = { version = "0.13", default-features = false, features = ["json", "rustls"] }
serde = { version = "1", features = ["derive"] }
serde_json = "1"
thiserror = "2"
tokio = { version = "1", features = ["full"] }

[dev-dependencies]
mockall = "0.15"
tower = "0.5"
`

const slipControllerImpl = `use crate::rest::controller::{SlipController, SlipControllerError, SlipControllerImpl};
use crate::rest::types::slip::Slip;

impl SlipController for SlipControllerImpl {
    fn echo_slip(
        &self,
        _id: &str,
        _lang: Option<String>,
        body: Slip,
    ) -> Result<Slip, SlipControllerError> {
        Ok(body)
    }
}
`

const slipWireTest = `use std::sync::{Arc, Mutex};

use axum::body::{to_bytes, Body};
use axum::http::Request;
use tower::ServiceExt;

use songe_slips::rest::adapter::slip_rest_client::{SlipRestClient, SlipRestClientConfig};
use songe_slips::rest::controller::{SlipController, SlipControllerError, SlipControllerImpl};
use songe_slips::rest::driver::http_driver::{HttpDriver, HttpDriverConfig};
use songe_slips::rest::port::slip_client::SlipClient;
use songe_slips::rest::types::slip::Slip;

fn driver() -> HttpDriver {
    HttpDriver::new(
        HttpDriverConfig {
            addr: "127.0.0.1:0".to_string(),
        },
        Arc::new(SlipControllerImpl::new(
            songe_slips::rest::controller::SlipControllerPorts {},
        )),
    )
}

async fn echo(body: &str) -> (u16, String) {
    let request = Request::builder()
        .method("POST")
        .uri("/slips/one")
        .header("content-type", "application/json")
        .body(Body::from(body.to_string()))
        .unwrap();

    let response = driver().router().oneshot(request).await.unwrap();
    let status = response.status().as_u16();
    let bytes = to_bytes(response.into_body(), usize::MAX).await.unwrap();

    (status, String::from_utf8(bytes.to_vec()).unwrap())
}

const NULLS: &str = r#"{"text":"a","pinned":null,"mood":null,"count":null,"tags":[null,"x"],"place":null}"#;

#[tokio::test]
async fn null_absent_and_a_value_come_back_as_they_were_sent() {
    for body in [
        NULLS.to_string(),
        NULLS.replace(r#""place":null"#, r#""place":null,"remark":null"#),
        NULLS.replace(r#""place":null"#, r#""place":null,"remark":"kept""#),
        NULLS.replace(r#""place":null"#, r#""place":null,"extra":null,"choice":null"#),
        NULLS.replace(r#""place":null"#, r#""place":null,"extra":{"deep":[null]},"choice":"kept""#),
        NULLS
            .replace(r#""pinned":null"#, r#""pinned":"high""#)
            .replace(r#""mood":null"#, r#""mood":"calm""#)
            .replace(r#""count":null"#, r#""count":3"#)
            .replace(r#""place":null"#, r#""place":{"name":"home"}"#),
    ] {
        let (status, answer) = echo(&body).await;

        assert_eq!(status, 200, "{body} answered {answer}");
        assert_eq!(
            serde_json::from_str::<serde_json::Value>(&answer).unwrap(),
            serde_json::from_str::<serde_json::Value>(&body).unwrap()
        );
    }
}

#[tokio::test]
async fn a_required_nullable_property_that_is_missing_is_refused_by_name() {
    let (status, answer) = echo(&NULLS.replace(r#""pinned":null,"#, "")).await;

    assert_eq!(status, 422, "{answer}");
    assert!(answer.contains("missing field"), "{answer}");
    assert!(answer.contains("pinned"), "{answer}");
}

#[tokio::test]
async fn a_nullable_value_is_checked_as_the_client_sent_it() {
    for (body, property) in [
        (NULLS.replace(r#""pinned":null"#, r#""pinned":"x""#), "pinned"),
        (NULLS.replace(r#""mood":null"#, r#""mood":"wild""#), "mood"),
        (NULLS.replace(r#""mood":null"#, r#""mood":" calm ""#), "mood"),
        (NULLS.replace(r#""place":null"#, r#""place":null,"remark":"x""#), "remark"),
    ] {
        let (status, answer) = echo(&body).await;

        assert_eq!(status, 422, "{body} answered {answer}");
        assert!(answer.contains(property), "{body} answered {answer}");
    }

    let (status, answer) = echo(&NULLS.replace(r#""place":null"#, r#""place":null,"remark":" kept ""#)).await;

    assert_eq!(status, 200, "{answer}");
    assert!(answer.contains(r#""remark":" kept ""#), "{answer}");
}

type EchoCall = (String, Option<String>, Slip);

struct RecordingController {
    reached: Arc<Mutex<Vec<EchoCall>>>,
}

impl SlipController for RecordingController {
    fn echo_slip(
        &self,
        id: &str,
        lang: Option<String>,
        body: Slip,
    ) -> Result<Slip, SlipControllerError> {
        self.reached
            .lock()
            .unwrap()
            .push((id.to_string(), lang, body.clone()));

        Ok(body)
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn the_controller_gets_every_text_byte_for_byte_as_the_client_sent_it_to_a_real_server() {
    let reached = Arc::new(Mutex::new(Vec::new()));
    let mut driver = HttpDriver::new(
        HttpDriverConfig {
            addr: "127.0.0.1:0".to_string(),
        },
        Arc::new(RecordingController {
            reached: reached.clone(),
        }),
    );
    driver.bind().await.unwrap();

    let url = format!(
        "http://127.0.0.1:{}/slips/%20%20hello%20%20?lang=%20%20hello%20%20",
        driver.local_port().unwrap()
    );

    tokio::spawn(async move { driver.serve().await.unwrap() });

    for sent in ["  hello  ", "\t hello \n", "\u{a0}hello\u{2003}", "    "] {
        let body = serde_json::json!({
            "text": sent,
            "pinned": sent,
            "mood": null,
            "count": null,
            "tags": [sent],
            "place": { "name": sent },
            "nickname": sent,
            "remark": sent,
            "choice": sent,
        });

        let response = reqwest::Client::new()
            .post(&url)
            .json(&body)
            .send()
            .await
            .unwrap();

        assert_eq!(response.status().as_u16(), 200, "{sent:?}");
        assert_eq!(response.json::<serde_json::Value>().await.unwrap(), body);

        let (id, lang, slip) = reached.lock().unwrap().pop().unwrap();

        assert_eq!(id, "  hello  ");
        assert_eq!(lang.as_deref(), Some("  hello  "));
        assert_eq!(serde_json::to_value(slip).unwrap(), body);
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn the_client_and_the_server_keep_null_apart_from_absent() {
    let mut driver = driver();
    driver.bind().await.unwrap();

    let client = SlipRestClient::new(SlipRestClientConfig {
        base_url: format!("http://127.0.0.1:{}", driver.local_port().unwrap()),
    });

    tokio::spawn(async move { driver.serve().await.unwrap() });

    for (remark, extra) in [
        (None, None),
        (Some(None), Some(serde_json::Value::Null)),
        (Some(Some("kept".to_string())), Some(serde_json::json!(["kept"]))),
    ] {
        let slip = Slip {
            choice: extra.clone(),
            count: None,
            extra,
            mood: None,
            nickname: None,
            pinned: None,
            place: None,
            remark,
            tags: vec![None],
            text: "a".to_string(),
        };

        assert_eq!(client.echo_slip("one", None, slip.clone()).unwrap(), slip);
    }
}
`

func TestTheGeneratedServerAndClientCarryNullAbsentAndAValueApartOverTheWire(t *testing.T) {
	t.Parallel()

	cargo, err := exec.LookPath("cargo")
	if err != nil {
		t.Fatalf("this test drives the generated router through cargo and cargo is not on PATH: %v", err)
	}

	files, err := restrust.Generate([]byte(slipSpec), restrust.Options{Service: "songe-slips", Side: restrust.SideBoth})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	root := t.TempDir()

	write := func(rel, content string) {
		t.Helper()

		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("making %s: %v", filepath.Dir(p), err)
		}

		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatalf("writing %s: %v", p, err)
		}
	}

	write("Cargo.toml", slipCrateManifest+layerFeatures)
	write("src/lib.rs", "pub mod rest;\n")

	for _, f := range files {
		if strings.HasSuffix(f.Path, ".rs") {
			write(filepath.Join("src", "rest", f.Path), f.Content)
		}
	}

	write("src/rest/controller/slip_controller.rs", slipControllerImpl)
	write("tests/wire.rs", slipWireTest)

	runCargo(t, cargo, root, "clippy", "--all-targets", "--", "-D", "warnings")
	runCargo(t, cargo, root, "test", "--test", "wire")
}

const lineSpec = `
openapi: 3.1.0
info:
  title: Lines API
  version: 1.0.0
paths:
  /chats/{chatId}/lines:
    get:
      operationId: streamChatLines
      x-controller: chat
      x-ports: [ChatLineStore]
      x-stream:
        from: ChatLine
        key: chatId
        adapters: [memory]
      parameters:
        - name: chatId
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: The lines of one chat
          content:
            text/event-stream:
              schema:
                $ref: "#/components/schemas/LineEvent"
components:
  schemas:
    ChatLine:
      type: object
      x-store:
        key: lineId
        lookups: []
        adapters: [sqlite, memory]
      required: [lineId, chatId, count, flag]
      properties:
        lineId:
          type: string
        chatId:
          type: string
        count:
          type: [integer, "null"]
        flag:
          type: [boolean, "null"]
        maybe:
          type: [integer, "null"]
        plain:
          type: integer
        remark:
          type: [string, "null"]
    LineEvent:
      type: object
      required: [chatId, count, flag]
      properties:
        chatId:
          type: string
        count:
          type: [integer, "null"]
        flag:
          type: [boolean, "null"]
        maybe:
          type: [integer, "null"]
        plain:
          type: integer
        remark:
          type: [string, "null"]
`

func TestAStreamedEventWithNumbersAndBooleansThatMayBeNullOrAbsentPassesClippy(t *testing.T) {
	t.Parallel()

	cargo, err := exec.LookPath("cargo")
	if err != nil {
		t.Fatalf("this test compiles the generated stores through cargo and cargo is not on PATH: %v", err)
	}

	files, err := restrust.Generate([]byte(lineSpec), restrust.Options{Service: "songe-hello", Side: restrust.SideServer})
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	root := t.TempDir()
	content := map[string]string{
		"Cargo.toml":                             guardedCrateManifest + layerFeatures,
		"src/lib.rs":                             "pub mod rest;\n",
		"src/rest/controller/chat_controller.rs": "",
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
}

func TestAPathParameterDeclaredTwiceIsRefusedByName(t *testing.T) {
	const declared = "        - name: id\n          in: path\n          required: true\n          schema:\n            type: string\n"

	twice := strings.Replace(slipSpec, declared, declared+strings.Replace(declared, "type: string", "type: integer", 1), 1)
	if twice == slipSpec {
		t.Fatal("the path parameter was never found, the fixture moved")
	}

	parseRefusal(t, twice, `reading POST /slips/{id}: path parameter "id" is declared twice`)
}

func TestAVerifierSubjectWithAPropertyThatAllowsNullIsRefusedNamingNullAndNotOptional(t *testing.T) {
	spec := specWithAGoogleVerifier(t)

	broken := strings.Replace(spec, "        email:\n          type: string\n", "        email:\n          type: [string, \"null\"]\n", 1)
	if broken == spec {
		t.Fatal("the property email was never found, the fixture moved")
	}

	_, err := restrust.Parse([]byte(broken))
	if err == nil || !strings.Contains(err.Error(), `verifyToken port "GoogleVerifier" names subject "GoogleIdentity", whose property "email" allows null and is of type string, subject is a schema that holds at least one property, each a required string`) {
		t.Fatalf("a subject property that allows null was not refused by its reason: %v", err)
	}
}
