package restrust_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/crateports"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/restrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const guardedSpec = `
openapi: 3.1.0
info:
  title: Hello API
  version: 1.0.0
paths:
  /greetings:
    post:
      operationId: createGreeting
      x-controller: greeting
      x-ports: [GreetingStore]
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/CreateGreetingRequest"
      responses:
        "201":
          description: The created greeting
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Greeting"
  /greetings/{id}:
    get:
      operationId: getGreeting
      x-controller: greeting
      x-ports: [GreetingStore]
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: The greeting
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Greeting"
  /greetings/{id}/count:
    post:
      operationId: countGreeting
      x-controller: greeting
      x-ports: [GreetingStore]
      x-auth: bearer
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: The counted greeting
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Greeting"
  /greetings/{id}/events:
    get:
      operationId: streamGreetingEvents
      x-controller: greeting
      x-ports: [GreetingStore]
      x-auth: bearer
      x-stream:
        from: Greeting
        key: id
        adapters: [memory]
      parameters:
        - name: id
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: The events of one greeting
          content:
            text/event-stream:
              schema:
                $ref: "#/components/schemas/GreetingEvent"
components:
  schemas:
    CreateGreetingRequest:
      type: object
      required: [name]
      properties:
        name:
          type: string
    Greeting:
      type: object
      x-store:
        key: id
        lookups:
          - { by: [name], answers: page }
        adapters: [sqlite, memory]
      required: [id, name, count]
      properties:
        id:
          type: string
        name:
          type: string
        count:
          type: integer
    GreetingEvent:
      type: object
      required: [id, count]
      properties:
        id:
          type: string
        count:
          type: integer
`

func generateSpec(t *testing.T, spec string, opts restrust.Options) map[string]restrust.File {
	t.Helper()

	files, err := restrust.Generate([]byte(spec), opts)
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	byPath := map[string]restrust.File{}
	for _, f := range files {
		byPath[f.Path] = f
	}

	return byPath
}

func paths(files map[string]restrust.File) []string {
	out := make([]string, 0, len(files))
	for p := range files {
		out = append(out, p)
	}

	sort.Strings(out)

	return out
}

func TestAnXAuthOperationGuardsTheHandlerWithTheAuthenticationControllerAndHandsTheSubjectToTheController(t *testing.T) {
	files := generateSpec(t, guardedSpec, restrust.Options{Service: "songe-hello"})

	driver := files["driver/zz_generated_http_driver.rs"].Content

	for _, want := range []string{
		"use crate::rest::controller::{AuthenticationController, AuthenticationControllerError};",
		"use crate::types::subject::Subject;",
		"pub(crate) authentication_controller: Arc<dyn AuthenticationController + Send + Sync>,",
		"authentication_controller: Arc<dyn AuthenticationController + Send + Sync>) -> Self {",
		"fn authenticate(state: &HttpState, headers: &HeaderMap) -> Result<Subject, Rejection> {",
		`if !scheme.eq_ignore_ascii_case("bearer") {`,
		`reject(StatusCode::UNAUTHORIZED, "authentication", error.to_string())`,
		"async fn count_greeting(State(state): State<HttpState>, headers: HeaderMap, Path(id): Path<String>)",
		"let subject = authenticate(&state, &headers)?;",
		".count_greeting(subject, &id)",
	} {
		if !strings.Contains(driver, want) {
			t.Errorf("the driver lacks %q\n%s", want, driver)
		}
	}

	if strings.Contains(driver, "TicketVerifier") || strings.Contains(driver, "port::") {
		t.Errorf("the driver sees an adapter port\n%s", driver)
	}

	for path, wants := range map[string][]string{
		"controller/zz_generated_authentication_controller.rs": {
			"fn authenticate(&self, ticket: &str) -> Result<Subject, AuthenticationControllerError>;",
			"#[error(\"verifying the ticket: refused: {reason}\")]",
		},
		"controller/zz_generated_authentication_controller_impl.rs": {
			"use crate::port::ticket_verifier::{TicketVerifier, TicketVerifierError};",
			"pub ticket_verifier: Arc<dyn TicketVerifier + Send + Sync>,",
		},
	} {
		for _, want := range wants {
			if !strings.Contains(files[path].Content, want) {
				t.Errorf("%s lacks %q\n%s", path, want, files[path].Content)
			}
		}
	}

	if strings.Contains(driver, "async fn get_greeting(State(state): State<HttpState>, headers: HeaderMap") {
		t.Errorf("an operation without x-auth gained a header extractor\n%s", driver)
	}

	controller := files["controller/zz_generated_greeting_controller.rs"].Content

	for _, want := range []string{
		"use crate::types::subject::Subject;",
		"fn count_greeting(&self, subject: Subject, id: &str) -> Result<Greeting, GreetingControllerError>;",
		"fn get_greeting(&self, id: &str) -> Result<Greeting, GreetingControllerError>;",
	} {
		if !strings.Contains(controller, want) {
			t.Errorf("the controller lacks %q\n%s", want, controller)
		}
	}

	for _, unexpected := range []string{"port/zz_generated_ticket_verifier.rs", "types/zz_generated_subject.rs"} {
		if _, emitted := files[unexpected]; emitted {
			t.Errorf("%s was emitted by the cell, the crate root owns it", unexpected)
		}
	}
}

func TestAnXStreamOperationAnswersAnEventStreamFromASubscribePortTheControllerConsumes(t *testing.T) {
	files := generateSpec(t, guardedSpec, restrust.Options{Service: "songe-hello"})

	driver := files["driver/zz_generated_http_driver.rs"].Content

	for _, want := range []string{
		"fn event_stream<T, W>(events: std::sync::mpsc::Receiver<T>) -> Response",
		"match events.recv_timeout(EVENT_STREAM_KEEP_ALIVE) {",
		`Err(std::sync::mpsc::RecvTimeoutError::Timeout) => Some(Bytes::from_static(b": keep-alive\n\n")),`,
		`HeaderValue::from_static("text/event-stream")`,
		"async fn stream_greeting_events(State(state): State<HttpState>, headers: HeaderMap, Path(id): Path<String>) -> Result<Response, Rejection> {",
		"Ok(event_stream::<GreetingEvent, GreetingEventWire>(events))",
	} {
		if !strings.Contains(driver, want) {
			t.Errorf("the driver lacks %q\n%s", want, driver)
		}
	}

	controller := files["controller/zz_generated_greeting_controller.rs"].Content + files["controller/zz_generated_greeting_controller_impl.rs"].Content

	for _, want := range []string{
		"use crate::rest::port::greeting_event_subscribe::{GreetingEventSubscribe, GreetingEventSubscribeError};",
		"fn stream_greeting_events(&self, subject: Subject, id: &str) -> Result<std::sync::mpsc::Receiver<GreetingEvent>, GreetingControllerError>;",
		"pub(crate) greeting_event_subscribe: Arc<dyn GreetingEventSubscribe + Send + Sync>,",
		`#[error("subscribing to greeting_event events for {id:?}")]`,
	} {
		if !strings.Contains(controller, want) {
			t.Errorf("the controller lacks %q\n%s", want, controller)
		}
	}

	port := files["port/zz_generated_greeting_event_subscribe.rs"].Content

	if !strings.Contains(port, "fn subscribe(&self, key: &str) -> Result<std::sync::mpsc::Receiver<GreetingEvent>, GreetingEventSubscribeError>;") {
		t.Errorf("the subscribe port lacks its method\n%s", port)
	}
}

func TestAStreamThatDeclaresAnAdapterProvidesItsFeedInsteadOfRequiringThePort(t *testing.T) {
	files := generateSpec(t, guardedSpec, restrust.Options{Service: "songe-hello"})

	m, err := cellmanifest.Parse([]byte(files[cellmanifest.FileName].Content))
	if err != nil {
		t.Fatalf("parsing the manifest: %v", err)
	}

	if !reflect.DeepEqual(m.Requires.Ports, []string{"TicketVerifier"}) {
		t.Errorf("requires.ports = %q", m.Requires.Ports)
	}

	feed, provided := adapterNamed(m, "greeting_event_memory_feed")
	if !provided {
		t.Fatalf("the memory feed was not provided: %+v", m.Provides.Adapters)
	}

	if feed.Implements != "GreetingEventSubscribe" {
		t.Errorf("the feed implements %q", feed.Implements)
	}

	store, provided := adapterNamed(m, "sqlite")
	if !provided {
		t.Fatalf("the sqlite store was not provided: %+v", m.Provides.Adapters)
	}

	if !reflect.DeepEqual(store.Ports, []string{"GreetingEventSubscribe"}) {
		t.Errorf("the store consumes %q, a save must reach the feed", store.Ports)
	}

	if !reflect.DeepEqual(m.Provides.Drivers[0].Requires, []string{"GreetingController", "AuthenticationController"}) {
		t.Errorf("driver requires = %q", m.Provides.Drivers[0].Requires)
	}

	authentication := cellmanifest.Controller{Trait: "AuthenticationController", Impl: "AuthenticationControllerImpl", Module: "rest::controller", Ports: []string{"TicketVerifier"}}

	if len(m.Provides.Controllers) != 2 || !reflect.DeepEqual(m.Provides.Controllers[1], authentication) {
		t.Errorf("controllers = %+v", m.Provides.Controllers)
	}

	if !reflect.DeepEqual(m.Provides.Controllers[0].Ports, []string{"GreetingEventSubscribe", "GreetingStore"}) {
		t.Errorf("controller ports = %q", m.Provides.Controllers[0].Ports)
	}

	traits := []string{}
	for _, p := range m.Provides.Ports {
		traits = append(traits, p.Trait+" "+p.Module)
	}

	want := []string{
		"GreetingStore rest::port::greeting_store",
		"GreetingEventSubscribe rest::port::greeting_event_subscribe",
	}

	if !reflect.DeepEqual(traits, want) {
		t.Errorf("ports\n got %q\nwant %q", traits, want)
	}
}

func TestTheClientSideEmitsAClientPortAndAReqwestAdapterNamedPerControllerAndNoDriver(t *testing.T) {
	files := generateSpec(t, guardedSpec, restrust.Options{Service: "songe-hello", Side: restrust.SideClient})

	want := []string{
		"adapter/mod.rs",
		"adapter/zz_generated_greeting_rest_client.rs",
		"adapter/zz_generated_wire.rs",
		"controller/mod.rs",
		"driver/mod.rs",
		"mod.rs",
		"port/mod.rs",
		"port/zz_generated_greeting_client.rs",
		"types/mod.rs",
		"types/zz_generated_create_greeting_request.rs",
		"types/zz_generated_greeting.rs",
		"types/zz_generated_greeting_event.rs",
		"zz_generated_cell.yaml",
	}

	if got := paths(files); !reflect.DeepEqual(got, want) {
		t.Fatalf("emitted paths\n got %q\nwant %q", got, want)
	}

	port := files["port/zz_generated_greeting_client.rs"].Content

	for _, want := range []string{
		"#[cfg_attr(test, mockall::automock)]",
		"pub trait GreetingClient: Send + Sync {",
		"fn create_greeting(&self, body: CreateGreetingRequest) -> Result<Greeting, GreetingClientError>;",
		"fn count_greeting(&self, id: &str) -> Result<Greeting, GreetingClientError>;",
		"fn stream_greeting_events(&self, id: &str) -> Result<std::sync::mpsc::Receiver<GreetingEvent>, GreetingClientError>;",
		"Authentication { operation: String, message: String },",
		"RateLimiting { operation: String, message: String },",
	} {
		if !strings.Contains(port, want) {
			t.Errorf("the client port lacks %q\n%s", want, port)
		}
	}

	adapter := files["adapter/zz_generated_greeting_rest_client.rs"].Content

	for _, want := range []string{
		"use crate::port::token_source::TokenSource;",
		"pub fn new(config: GreetingRestClientConfig, token_source: Arc<dyn TokenSource + Send + Sync>) -> Self {",
		`.request(reqwest::Method::POST, format!("{}/greetings/{}/count", self.base_url, id))`,
		"let request = request.bearer_auth(self.bearer(operation)?);",
		"self.block(stream_events::<GreetingEventWire, GreetingEvent>(operation, request))",
		"self.block(answer::<GreetingWire>(operation, request)).map(Greeting::from)",
		`"authentication" => GreetingClientError::Authentication { operation, message: wire.message },`,
		`eprintln!("reading the event stream: {}", error_chain(&error));`,
	} {
		if !strings.Contains(adapter, want) {
			t.Errorf("the client adapter lacks %q\n%s", want, adapter)
		}
	}

	if strings.Contains(files["driver/mod.rs"].Content, "pub mod") {
		t.Errorf("the client side emitted a driver\n%s", files["driver/mod.rs"].Content)
	}

	m, err := cellmanifest.Parse([]byte(files[cellmanifest.FileName].Content))
	if err != nil {
		t.Fatalf("parsing the manifest: %v", err)
	}

	if len(m.Provides.Drivers) != 0 || len(m.Provides.Controllers) != 0 {
		t.Errorf("the client side provides drivers %+v and controllers %+v", m.Provides.Drivers, m.Provides.Controllers)
	}

	if len(m.Provides.Adapters) != 1 || m.Provides.Adapters[0].Name != "rest_greeting_client" || !reflect.DeepEqual(m.Provides.Adapters[0].Ports, []string{"TokenSource"}) {
		t.Errorf("adapters = %+v", m.Provides.Adapters)
	}

	traits := []string{}
	for _, p := range m.Provides.Ports {
		traits = append(traits, p.Trait)
	}

	if !reflect.DeepEqual(traits, []string{"GreetingClient"}) {
		t.Errorf("ports = %q", traits)
	}

	if !reflect.DeepEqual(m.Requires.Ports, []string{"TokenSource"}) {
		t.Errorf("requires.ports = %q", m.Requires.Ports)
	}
}

func TestAClientWithoutAnyXAuthTakesNoTokenSource(t *testing.T) {
	files := generateSpec(t, helloSpec, restrust.Options{Service: "songe-hello", Side: restrust.SideClient})

	adapter := files["adapter/zz_generated_greeting_rest_client.rs"].Content

	if strings.Contains(adapter, "TokenSource") {
		t.Errorf("a client with no x-auth operation names a token source\n%s", adapter)
	}

	if !strings.Contains(adapter, "pub fn new(config: GreetingRestClientConfig) -> Self {") {
		t.Errorf("the client adapter new takes more than its config\n%s", adapter)
	}

	m, err := cellmanifest.Parse([]byte(files[cellmanifest.FileName].Content))
	if err != nil {
		t.Fatalf("parsing the manifest: %v", err)
	}

	if len(m.Provides.Adapters[0].Ports) != 0 || len(m.Requires.Ports) != 0 {
		t.Errorf("adapter ports = %q, requires = %q", m.Provides.Adapters[0].Ports, m.Requires.Ports)
	}
}

func TestTheServerSideIsTheDefaultAndEmitsNoClient(t *testing.T) {
	files := generateSpec(t, helloSpec, restrust.Options{Service: "songe-hello"})

	for _, unexpected := range []string{
		"adapter/zz_generated_greeting_rest_client.rs",
		"port/zz_generated_greeting_client.rs",
		"port/zz_generated_token_source.rs",
		"port/zz_generated_ticket_verifier.rs",
		"types/zz_generated_subject.rs",
	} {
		if _, emitted := files[unexpected]; emitted {
			t.Errorf("%s was emitted for a server side cell without x-auth", unexpected)
		}
	}
}

func TestBothSidesEmitTheDriverAndTheClientInOneCell(t *testing.T) {
	files := generateSpec(t, guardedSpec, restrust.Options{Service: "songe-hello", Side: restrust.SideBoth})

	for _, want := range []string{
		"driver/zz_generated_http_driver.rs",
		"driver/zz_generated_wire.rs",
		"adapter/zz_generated_wire.rs",
		"adapter/zz_generated_greeting_rest_client.rs",
		"adapter/zz_generated_greeting_sqlite.rs",
		"port/zz_generated_greeting_client.rs",
		"port/zz_generated_greeting_event_subscribe.rs",
	} {
		if _, emitted := files[want]; !emitted {
			t.Errorf("%s was not emitted for a both sides cell", want)
		}
	}

	m, err := cellmanifest.Parse([]byte(files[cellmanifest.FileName].Content))
	if err != nil {
		t.Fatalf("parsing the manifest: %v", err)
	}

	if !reflect.DeepEqual(m.Requires.Ports, []string{"TicketVerifier", "TokenSource"}) {
		t.Errorf("requires.ports = %q", m.Requires.Ports)
	}
}

func streamRefusal(t *testing.T, block, want string) {
	t.Helper()

	spec := strings.Replace(guardedSpec, "      x-stream:\n        from: Greeting\n        key: id\n        adapters: [memory]\n", block, 1)

	_, err := restrust.Generate([]byte(spec), restrust.Options{Service: "songe-hello"})
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("wanted a refusal naming %q, got %v", want, err)
	}
}

func TestTheWordFormOfXStreamIsRefusedInFavourOfTheObject(t *testing.T) {
	streamRefusal(t, "      x-stream: events\n", `x-stream is "events", it is an object naming from, key and adapters`)
}

func TestAStreamThatNamesNoFromOrNoAdaptersIsRefusedByName(t *testing.T) {
	streamRefusal(t, "      x-stream:\n        adapters: [memory]\n", "x-stream names no from")
	streamRefusal(t, "      x-stream:\n        from: Greeting\n        key: id\n", "x-stream names no adapters")
}

func TestAStreamReadingFromASchemaThatIsNotAStoreIsRefusedByName(t *testing.T) {
	streamRefusal(t, "      x-stream:\n        from: CreateGreetingRequest\n        adapters: [memory]\n", `x-stream reads from "CreateGreetingRequest", which is not an x-store schema`)
}

func TestAnUnknownFeedAdapterKindIsRefusedWithTheKindsThatAreAllowed(t *testing.T) {
	streamRefusal(t, "      x-stream:\n        from: Greeting\n        key: id\n        adapters: [kafka]\n", `adapter kind "kafka", a feed adapter is one of memory`)
}

func TestAnEventCarryingAPropertyTheStoredRecordDoesNotHoldIsRefusedByName(t *testing.T) {
	spec := strings.Replace(
		guardedSpec,
		"    GreetingEvent:\n      type: object\n      required: [id, count]\n      properties:\n        id:\n          type: string\n        count:\n          type: integer\n",
		"    GreetingEvent:\n      type: object\n      required: [id, count, missing]\n      properties:\n        id:\n          type: string\n        count:\n          type: integer\n        missing:\n          type: string\n",
		1,
	)

	_, err := restrust.Generate([]byte(spec), restrust.Options{Service: "songe-hello"})
	if err == nil || !strings.Contains(err.Error(), `property "missing" is not a property of "Greeting"`) {
		t.Fatalf("an event field the record does not carry was not refused by name: %v", err)
	}
}

func adapterNamed(m cellmanifest.Manifest, name string) (cellmanifest.Adapter, bool) {
	for _, adapter := range m.Provides.Adapters {
		if adapter.Name == name {
			return adapter, true
		}
	}

	return cellmanifest.Adapter{}, false
}

func TestASideThatIsNotServerClientOrBothIsRefused(t *testing.T) {
	_, err := restrust.Generate([]byte(helloSpec), restrust.Options{Service: "songe-hello", Side: "proxy"})
	if err == nil || !strings.Contains(err.Error(), `side "proxy"`) {
		t.Fatalf("side proxy was not refused by name: %v", err)
	}
}

func TestAnXAuthValueOtherThanBearerIsRefused(t *testing.T) {
	spec := strings.Replace(guardedSpec, "x-auth: bearer\n      x-stream:", "x-auth: basic\n      x-stream:", 1)

	_, err := restrust.Generate([]byte(spec), restrust.Options{Service: "songe-hello"})
	if err == nil || !strings.Contains(err.Error(), `x-auth is "basic"`) {
		t.Fatalf("x-auth basic was not refused by name: %v", err)
	}
}

func TestAnXStreamOperationThatIsNotAGetIsRefused(t *testing.T) {
	spec := strings.Replace(guardedSpec, "x-auth: bearer\n      parameters:", "x-auth: bearer\n      x-stream:\n        from: Greeting\n        key: id\n        adapters: [memory]\n      parameters:", 1)

	_, err := restrust.Generate([]byte(spec), restrust.Options{Service: "songe-hello"})
	if err == nil || !strings.Contains(err.Error(), "x-stream is only allowed on a GET operation") {
		t.Fatalf("x-stream on a POST was not refused: %v", err)
	}
}

func TestAnXStreamOperationWithoutAnEventStreamSchemaIsRefused(t *testing.T) {
	spec := strings.Replace(guardedSpec, "            text/event-stream:\n", "            application/json:\n", 1)

	_, err := restrust.Generate([]byte(spec), restrust.Options{Service: "songe-hello"})
	if err == nil || !strings.Contains(err.Error(), "text/event-stream schema") {
		t.Fatalf("a stream operation without an event schema was not refused: %v", err)
	}
}

func TestXPortsMayNameTheSubscribePortOfItsOwnStreamAndNoOther(t *testing.T) {
	named := strings.Replace(guardedSpec, "x-ports: [GreetingStore]\n      x-auth: bearer\n      x-stream:", "x-ports: [GreetingStore, GreetingEventSubscribe]\n      x-auth: bearer\n      x-stream:", 1)

	if _, err := restrust.Generate([]byte(named), restrust.Options{Service: "songe-hello"}); err != nil {
		t.Fatalf("naming the subscribe port of the stream operation was refused: %v", err)
	}

	foreign := strings.Replace(guardedSpec, "x-ports: [GreetingStore]\n      x-auth: bearer\n      parameters:", "x-ports: [GreetingStore, GreetingEventSubscribe]\n      x-auth: bearer\n      parameters:", 1)

	_, err := restrust.Generate([]byte(foreign), restrust.Options{Service: "songe-hello"})
	if err == nil || !strings.Contains(err.Error(), "a subscribe port is <Event>Subscribe of an x-stream operation") {
		t.Fatalf("a subscribe port on a plain operation was not refused: %v", err)
	}
}

const guardedCrateManifest = `[workspace]

[package]
name = "songe-hello"
version = "0.1.0"
edition = "2021"

[dependencies]
aws-lc-rs = "1"
axum = "0.8"
http-body-util = { version = "0.1", features = ["channel"] }
reqwest = { version = "0.13", default-features = false, features = ["json", "rustls"] }
rusqlite = { version = "0.40", features = ["bundled"] }
serde = { version = "1", features = ["derive"] }
serde_json = "1"
thiserror = "2"
tokio = { version = "1", features = ["full"] }

[dev-dependencies]
mockall = "0.15"
`

const guardedCrateLib = `pub mod port;
pub mod rest;
pub mod types;
`

const guardedGreetingControllerImpl = `use crate::rest::controller::{
    GreetingController, GreetingControllerError, GreetingControllerImpl,
};
use crate::rest::types::create_greeting_request::CreateGreetingRequest;
use crate::rest::types::greeting::Greeting;
use crate::rest::types::greeting_event::GreetingEvent;
use crate::types::subject::Subject;

impl GreetingController for GreetingControllerImpl {
    fn create_greeting(
        &self,
        body: CreateGreetingRequest,
    ) -> Result<Greeting, GreetingControllerError> {
        let greeting = Greeting {
            count: 0,
            id: body.name.clone(),
            name: body.name,
        };

        self.greeting_store
            .put(greeting.clone())
            .map_err(|source| GreetingControllerError::GreetingStore {
                id: greeting.id.clone(),
                source: Box::new(source),
            })?;

        Ok(greeting)
    }

    fn get_greeting(&self, id: &str) -> Result<Greeting, GreetingControllerError> {
        self.greeting_store
            .get(id)
            .map_err(|source| GreetingControllerError::GreetingStore {
                id: id.to_string(),
                source: Box::new(source),
            })?
            .ok_or(GreetingControllerError::NotFound { id: id.to_string() })
    }

    fn count_greeting(&self, subject: Subject, id: &str) -> Result<Greeting, GreetingControllerError> {
        let mut greeting = self.get_greeting(id)?;
        greeting.count += 1;
        greeting.name = subject.id;

        Ok(greeting)
    }

    fn stream_greeting_events(
        &self,
        _subject: Subject,
        id: &str,
    ) -> Result<std::sync::mpsc::Receiver<GreetingEvent>, GreetingControllerError> {
        self.greeting_event_subscribe
            .subscribe(id)
            .map_err(|source| GreetingControllerError::GreetingEventSubscribe {
                id: id.to_string(),
                source: Box::new(source),
            })
    }
}
`

const guardedPublishTest = `use std::sync::{Arc, Mutex};

use songe_hello::rest::adapter::greeting_memory::{GreetingMemoryStore, GreetingMemoryStoreConfig};
use songe_hello::rest::adapter::greeting_sqlite::{GreetingSqliteStore, GreetingSqliteStoreConfig};
use songe_hello::rest::port::greeting_event_subscribe::{
    GreetingEventSubscribe, GreetingEventSubscribeError,
};
use songe_hello::rest::port::greeting_store::GreetingStore;
use songe_hello::rest::types::greeting::Greeting;
use songe_hello::rest::types::greeting_event::GreetingEvent;

#[derive(Default)]
struct RecordingPublisher {
    published: Mutex<Vec<String>>,
}

impl GreetingEventSubscribe for RecordingPublisher {
    fn subscribe(
        &self,
        key: &str,
    ) -> Result<std::sync::mpsc::Receiver<GreetingEvent>, GreetingEventSubscribeError> {
        Err(GreetingEventSubscribeError::Subscribe {
            key: key.to_string(),
            source: "the recording publisher holds no subscriber".into(),
        })
    }

    fn publish(&self, key: &str, _event: GreetingEvent) -> Result<(), GreetingEventSubscribeError> {
        self.published.lock().unwrap().push(key.to_string());

        Ok(())
    }
}

fn greeting(id: &str) -> Greeting {
    Greeting {
        count: 0,
        id: id.to_string(),
        name: "kay".to_string(),
    }
}

fn publishes_only_the_put(store: &dyn GreetingStore, publisher: &RecordingPublisher) {
    store.put(greeting("greeting-1")).unwrap();
    store.delete("greeting-1").unwrap();

    assert_eq!(
        *publisher.published.lock().unwrap(),
        vec!["greeting-1".to_string()]
    );
}

#[test]
fn a_store_feeding_a_stream_publishes_nothing_on_delete() {
    let sqlite_publisher = Arc::new(RecordingPublisher::default());
    let path = std::path::Path::new(env!("CARGO_TARGET_TMPDIR")).join("publish.db");
    let sqlite = GreetingSqliteStore::new(
        GreetingSqliteStoreConfig {
            path: path.display().to_string(),
        },
        sqlite_publisher.clone(),
    )
    .unwrap();

    publishes_only_the_put(&sqlite, &sqlite_publisher);

    let memory_publisher = Arc::new(RecordingPublisher::default());
    let memory = GreetingMemoryStore::new(
        GreetingMemoryStoreConfig { capacity: 8 },
        memory_publisher.clone(),
    )
    .unwrap();

    publishes_only_the_put(&memory, &memory_publisher);
}
`

func WriteCrateRootPorts(t *testing.T, write func(rel, content string), header string) {
	t.Helper()

	write("src/types/mod.rs", header+"\n\npub mod zz_generated_subject;\n\npub use zz_generated_subject as subject;\n")
	write("src/types/"+crateports.SubjectFile, crateports.SubjectSource(header))
	write("src/port/mod.rs", header+"\n\npub mod zz_generated_ticket_verifier;\npub mod zz_generated_token_source;\n\npub use zz_generated_ticket_verifier as ticket_verifier;\n\npub use zz_generated_token_source as token_source;\n")
	write("src/port/"+crateports.TicketVerifierFile, ticketVerifierSource(t, header))
	write("src/port/"+crateports.TokenSourceFile, crateports.TokenSourceSource(header))
}

func ticketVerifierSource(t *testing.T, header string) string {
	t.Helper()

	port, err := crateports.TicketVerifier(nil)
	if err != nil {
		t.Fatal(err)
	}

	files, err := port.RustFiles(header, "crate::")
	if err != nil {
		t.Fatal(err)
	}

	return files[0].Content
}

func TestTheGuardedCellWithBothSidesCompilesOnceTheUserWritesTheControllerImplAndItsStreamedStorePublishesNothingOnDelete(t *testing.T) {
	t.Parallel()

	cargo, err := exec.LookPath("cargo")
	if err != nil {
		t.Skip("cargo is not on PATH")
	}

	files, err := restrust.Generate([]byte(guardedSpec), restrust.Options{Service: "songe-hello", Side: restrust.SideBoth})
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

	write("Cargo.toml", guardedCrateManifest+layerFeatures)
	write("src/lib.rs", guardedCrateLib)
	WriteCrateRootPorts(t, write, "// Code generated by a test. DO NOT EDIT.")

	for _, f := range files {
		if !strings.HasSuffix(f.Path, ".rs") {
			continue
		}

		write(filepath.Join("src", "rest", f.Path), f.Content)
	}

	write("src/rest/controller/greeting_controller.rs", guardedGreetingControllerImpl)
	write("tests/publish.rs", guardedPublishTest)

	runCargo(t, cargo, root, "clippy", "--workspace", "--all-targets", "--", "-D", "warnings")
	runCargo(t, cargo, root, "test", "--test", "publish")
}

func TestAControllerWithTheReservedNameAuthenticationIsRefusedNamingTheKeyAndOnlyBesideALogin(t *testing.T) {
	named := func(spec string) error {
		_, err := restrust.Generate([]byte(strings.ReplaceAll(spec, "x-controller: greeting", "x-controller: authentication")), restrust.Options{Service: "songe-hello"})

		return err
	}

	want := `emitting the rest cell: x-controller holds "authentication", which is a reserved word in a document with x-auth, because the engine writes the AuthenticationController itself, choose another name`
	if err := named(guardedSpec); err == nil || err.Error() != want {
		t.Errorf("want the refusal %q, got %v", want, err)
	}

	if err := named(helloSpec); err != nil {
		t.Errorf("a document without a login refuses the name: %v", err)
	}
}
