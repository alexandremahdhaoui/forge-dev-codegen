package vectorsrust_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/grpcrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/udprust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorsrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const combatProto = `syntax = "proto3";

package songe.combat.udp.v1;

service CombatDatagram {
  rpc Hello(Hello) returns (Welcome);
  rpc Turn(Turn) returns (Turn);
  rpc State(State) returns (Nothing);
}

message Hello {
  string secret = 1;
  string character_id = 2;
  uint64 level = 3;
}

message Welcome {
  string place = 1;
}

message Turn {
  string verb = 1;
}

message State {
  uint64 tick = 1;
}

message Nothing {}
`

const worldProto = `syntax = "proto3";

package songe.world.v1;

service World {
  rpc VerifyAdmission(VerifyAdmissionRequest) returns (VerifyAdmissionReply);
  rpc RefreshPresence(RefreshPresenceRequest) returns (RefreshPresenceReply);
}

message VerifyAdmissionRequest {
  string secret = 1;
  string character_id = 2;
}

message VerifyAdmissionReply {
  string world_instance = 1;
  string place = 2;
  string account_id = 3;
}

message RefreshPresenceRequest {
  repeated string character_ids = 1;
}

message RefreshPresenceReply {
  repeated string absent = 1;
}
`

const presenceOnlyWorldProto = `syntax = "proto3";

package songe.world.v1;

service World {
  rpc RefreshPresence(RefreshPresenceRequest) returns (RefreshPresenceReply);
}

message RefreshPresenceRequest {
  repeated string character_ids = 1;
}

message RefreshPresenceReply {
  repeated string absent = 1;
}
`

const grantJSON = `{ "world_instance": "w1", "place": "glade", "account_id": "a1" }`

const helloJSON = `{ "secret": "open", "character_id": "hero", "level": 3 }`

const clientGateCases = `
    {
      "case": "udp_a_hello_the_world_admits_is_welcomed_at_the_granted_place",
      "operation": "udp_hello",
      "input": { "sessionId": "0123456789abcdef", "secret": "open", "character_id": "hero", "level": 3 },
      "grant": ` + grantJSON + `,
      "controllerReply": { "place": "glade" },
      "expectedBody": { "sessionId": "0123456789abcdef", "place": "glade" }
    },
    {
      "case": "udp_a_turn_after_an_admitted_hello_comes_back",
      "operation": "udp_turn",
      "input": { "sessionId": "0123456789abcdef", "verb": "strike" },
      "hello": ` + helloJSON + `,
      "grant": ` + grantJSON + `,
      "controllerReply": { "verb": "strike" },
      "expectedBody": { "sessionId": "0123456789abcdef", "verb": "strike" }
    },
    {
      "case": "udp_a_hello_the_world_refuses_is_dropped",
      "operation": "udp_hello",
      "input": { "sessionId": "0123456789abcdef", "secret": "wrong", "character_id": "hero", "level": 3 },
      "gate": "refuse",
      "expectDropped": true
    },
    {
      "case": "udp_a_hello_again_from_a_new_address_is_admitted_with_its_grant",
      "operation": "udp_hello",
      "input": { "sessionId": "0123456789abcdef", "secret": "open", "character_id": "hero", "level": 3 },
      "grant": ` + grantJSON + `,
      "reconnect": true,
      "controllerReply": { "place": "glade" },
      "expectedBody": { "sessionId": "0123456789abcdef", "place": "glade" }
    },
    {
      "case": "udp_the_state_reaches_an_admitted_session_on_a_tick",
      "operation": "udp_state",
      "input": null,
      "hello": ` + helloJSON + `,
      "grant": ` + grantJSON + `,
      "expectPush": {
        "rpc": "State",
        "sessionIds": ["0123456789abcdef"],
        "payload": { "tick": 1 }
      }
    }`

func casesOf(body string) []byte {
	return []byte(`{"cases": [` + body + `]}`)
}

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()

	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("making %s: %v", filepath.Dir(p), err)
	}

	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", p, err)
	}
}

func worldClientCell(t *testing.T, proto string) ([]grpcrust.File, cellmanifest.Manifest) {
	t.Helper()

	files, err := grpcrust.Generate([]byte(proto), grpcrust.Options{Service: "songe-combat", Cell: "world_client", Side: grpcrust.SideClient})
	if err != nil {
		t.Fatalf("generating the world client cell: %v", err)
	}

	for _, f := range files {
		if f.Path == cellmanifest.FileName {
			m, err := cellmanifest.Parse([]byte(f.Content))
			if err != nil {
				t.Fatalf("parsing the world client manifest: %v", err)
			}

			return files, m
		}
	}

	t.Fatal("the world client cell answered no manifest")

	return nil, cellmanifest.Manifest{}
}

func clientGateCell(t *testing.T, world cellmanifest.Manifest) []udprust.File {
	t.Helper()

	adapters := []string{udprust.GateAdapterClient}

	files, err := udprust.Generate([]byte(combatProto), udprust.Options{
		Service: "songe-combat",
		Hello:   "Hello",
		Push:    []string{"State"},
		Gate: udprust.GateSpec{Adapters: &adapters, Client: map[string]interface{}{
			"port":    "WorldClient",
			"rpc":     "VerifyAdmission",
			"request": map[string]interface{}{"secret": "secret", "character_id": "character_id"},
		}},
		Cells: []cellmanifest.Manifest{world},
	})
	if err != nil {
		t.Fatalf("generating the client gate cell: %v", err)
	}

	return files
}

func standUpClientGateCrate(t *testing.T, worldOnDisk string) string {
	t.Helper()

	root := t.TempDir()

	worldFiles, world := worldClientCell(t, worldProto)
	if worldOnDisk != worldProto {
		worldFiles, _ = worldClientCell(t, worldOnDisk)
	}

	for _, f := range worldFiles {
		writeFile(t, root, filepath.Join("src", "world_client", f.Path), f.Content)
	}

	for _, f := range clientGateCell(t, world) {
		writeFile(t, root, filepath.Join("src", "udp", f.Path), f.Content)
	}

	return root
}

func verifyAdmissionGrant() *vectorsrust.Grant {
	module := "world_client::types::world_messages"
	field := func(name string, number int) cellmanifest.Field {
		return cellmanifest.Field{Name: name, Number: number, Kind: cellmanifest.FieldKindScalar, Scalar: "string"}
	}

	return &vectorsrust.Grant{
		Port: "WorldClient",
		Rpc:  "VerifyAdmission",
		Reply: cellmanifest.Message{Type: "VerifyAdmissionReply", Module: module, Fields: []cellmanifest.Field{
			field("world_instance", 1), field("place", 2), field("account_id", 3),
		}},
	}
}

func clientGateOptions(grant *vectorsrust.Grant) vectorsrust.Options {
	return vectorsrust.Options{
		Service: "songe-combat",
		Proto:   []byte(combatProto),
		Hello:   "Hello",
		Push:    []string{"State"},
		Grant:   grant,
	}
}

func TestTheVectorsReadTheGrantTypeAndFieldsFromTheClientManifestOfTheRpcTheGateNames(t *testing.T) {
	grant, err := vectorsrust.GrantOfCell(standUpClientGateCrate(t, worldProto), "udp")
	if err != nil {
		t.Fatalf("reading the grant: %v", err)
	}

	if want := verifyAdmissionGrant(); !reflect.DeepEqual(grant, want) {
		t.Fatalf("the grant\n got %+v\nwant %+v", grant, want)
	}
}

func TestACellWhoseGateCallsAnRpcNoCellManifestCarriesIsRefusedWithTheCarriedRpcs(t *testing.T) {
	_, err := vectorsrust.GrantOfCell(standUpClientGateCrate(t, presenceOnlyWorldProto), "udp")

	want := `reading the grant of cell "udp": the gate calls rpc "VerifyAdmission" on port "WorldClient" and no cell manifest carries it, the manifests carry WorldClient.RefreshPresence`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want a refusal naming %q", err, want)
	}
}

func TestAnAdmittingCaseUnderAClientGateHandsItsGrantToTheMockedGateAndAssertsTheControllerHelloReceivedIt(t *testing.T) {
	files, err := vectorsrust.Generate(nil, casesOf(clientGateCases), clientGateOptions(verifyAdmissionGrant()))
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	content := files[0].Content
	grantType := "songe_combat::world_client::types::world_messages::VerifyAdmissionReply"
	grantLiteral := grantType + ` { world_instance: "w1".to_string(), place: "glade".to_string(), account_id: "a1".to_string() }`

	for _, want := range []string{
		"fn hello(&self, request: Hello, context: &Context, grant: &" + grantType + ") -> Result<Welcome, CombatDatagramControllerError>;",
		"fn turn(&self, request: Turn, context: &Context) -> Result<Turn, CombatDatagramControllerError>;",
		"fn combat_datagram_gate(admission: Admission) -> MockCombatDatagramSessionGate {",
		"combat_datagram_gate(Admission::Admitted { grant: " + grantLiteral + " })",
		`combat_datagram_gate(Admission::Refused { reason: "refused by vectors-rust".to_string() })`,
		"    let expected_grant = " + grantLiteral + ";",
		".returning(move |request, _context, grant| {",
		"            assert_eq!(*grant, expected_grant);",
		".returning(|_request, _context, _grant| Ok(Welcome::default()));",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("the emitted file lacks %q\n%s", want, content)
		}
	}
}

func clientGateRefusal(t *testing.T, grant *vectorsrust.Grant, body, want string) {
	t.Helper()

	_, err := vectorsrust.Generate(nil, casesOf(body), clientGateOptions(grant))
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("generating reported %v, want %q", err, want)
	}
}

func TestAnAdmittingCaseUnderAClientGateThatNamesNoGrantIsRefusedByName(t *testing.T) {
	clientGateRefusal(t, verifyAdmissionGrant(),
		`{"case": "c", "operation": "udp_turn", "input": {"sessionId": "0123456789abcdef", "verb": "strike"}, "hello": `+helloJSON+`, "controllerReply": {"verb": "strike"}, "expectedBody": {"verb": "strike"}}`,
		`reading vector "c": the gate admits through a client adapter and the case names no grant, grant is the VerifyAdmissionReply the gate hands the controller`)
}

func TestARefusedCaseThatNamesAGrantIsRefusedByName(t *testing.T) {
	clientGateRefusal(t, verifyAdmissionGrant(),
		`{"case": "c", "operation": "udp_hello", "input": {"sessionId": "0123456789abcdef", "secret": "wrong"}, "gate": "refuse", "grant": `+grantJSON+`, "expectDropped": true}`,
		`reading vector "c": grant is set and gate is refuse, a refused hello reaches no controller`)
}

func TestACaseThatNamesAGrantOnACellWhoseGateDeclaresNoClientAdapterIsRefusedByName(t *testing.T) {
	clientGateRefusal(t, nil,
		`{"case": "c", "operation": "udp_hello", "input": {"sessionId": "0123456789abcdef", "secret": "open"}, "grant": `+grantJSON+`, "controllerReply": {"place": "glade"}, "expectedBody": {"place": "glade"}}`,
		`reading vector "c": grant is set and the cell gate declares no client adapter`)
}

func TestAGrantFieldTheReplyNeverDeclaresIsRefusedByName(t *testing.T) {
	clientGateRefusal(t, verifyAdmissionGrant(),
		`{"case": "c", "operation": "udp_hello", "input": {"sessionId": "0123456789abcdef", "secret": "open"}, "grant": {"zone": "north"}, "controllerReply": {"place": "glade"}, "expectedBody": {"place": "glade"}}`,
		`reading vector "c": reading grant: message "VerifyAdmissionReply" declares no field named zone`)
}
