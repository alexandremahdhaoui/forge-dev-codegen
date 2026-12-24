package vectorsrust_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/vectorsrust"
)

const (
	greeter      = "testdata/greeter"
	vectorsFile  = "tests/vectors.yaml"
	callsFile    = "controllers.yaml"
	restCell     = "src/driver/rest/forge-dev.yaml"
	restDocument = "api/greeter.v1.yaml"
)

func TestEveryVectorOfAProgramPassesAndAWrongDriverFailsItsVector(t *testing.T) {
	root := programtest.Copy(t, greeter)
	programtest.Build(t, root)
	target := t.TempDir()

	programtest.MustCargo(t, root, target, "clippy", "--all-targets", "--", "-D", "warnings")

	out := programtest.MustCargo(t, root, target, "test", "--test", "zz_generated_vectors")
	cases := strings.Count(programtest.Read(t, root, vectorsFile), "- case: ")

	if passed := strings.Count(out, " ... ok\n"); passed != cases {
		t.Fatalf("%d of %d vectors passed\n%s", passed, cases, out)
	}

	programtest.CheckLayers(t, root, target)

	for name, wrong := range map[string]struct{ file, old, replacement string }{
		"a_greeting_with_every_field_reaches_the_controller": {"src/driver/rest/mod.rs", "tags: body.tags", "tags: Vec::new()"},
		"a_page_holds_each_greeting":                         {"src/driver/rest/mod.rs", `query.get("after")`, `query.get("before")`},
		"a_ticket_gives_its_subject_to_the_controller":       {"src/driver/rest/mod.rs", "Some(token)", `Some("other")`},
		"grpc_every_scalar_comes_back":                       {"src/driver/grpc/mod.rs", "flag: message.flag", "flag: !message.flag"},
		"grpc_a_refusal_keeps_its_code":                      {"src/driver/grpc/mod.rs", "ErrorKind::NotFound => tonic::Code::NotFound", "ErrorKind::NotFound => tonic::Code::Internal"},
	} {
		right := programtest.Read(t, root, wrong.file)
		programtest.Change(t, root, wrong.file, wrong.old, wrong.replacement)

		out, err := programtest.Cargo(t, root, target, "test", "--test", "zz_generated_vectors", "--", "--exact", name)
		if err == nil || !strings.Contains(out, name+" ... FAILED") {
			t.Errorf("the vector %s accepts a wrong driver: %v\n%s", name, err, out)
		}

		programtest.Write(t, root, wrong.file, right)
	}
}

func vectorsOf(t *testing.T, cases string, changes ...string) (string, error) {
	t.Helper()

	root := programtest.Copy(t, greeter)
	programtest.Write(t, root, vectorsFile, "cases:\n  - "+cases+"\n")

	for i := 0; i < len(changes); i += 3 {
		programtest.Change(t, root, changes[i], changes[i+1], changes[i+2])
	}

	files, err := programtest.GenerateVectors(t, root)

	return files["tests/"+vectorsrust.VectorsFile], err
}

func TestAVectorThatCannotHappenIsRefusedByName(t *testing.T) {
	const (
		create = "operation: createGreeting, input: { name: Ada, mood: calm, tags: [] }"
		list   = "operation: listGreetings"
		count  = "operation: countGreeting, input: { greetingId: g1, step: 1 }"
		reply  = "controllerReply: { greetingId: g1, name: Ada }"
		open   = "operation: grpc_Open, input: { host: { name: Ada }, mood: calm }"
	)

	for what, tc := range map[string]struct{ vector, want string }{
		"no name":                                        {"{ " + create + " }", "vector 1 has no case, the key case names the test"},
		"a name that Rust cannot spell":                  {"{ case: a-b, " + create + " }", `vector "a-b": the name gives no function of Rust`},
		"an unknown key":                                 {"{ case: a, " + create + ", seed: 1 }", `vector "a": unknown key "seed"`},
		"no operation":                                   {"{ case: a }", `vector "a": it has no operation`},
		"an operation that no driver serves":             {"{ case: a, operation: grpc_Fly }", `vector "a": no driver serves grpc_Fly, the operations are countGreeting, createGreeting, dropGreeting, grpc_Close, grpc_List, grpc_Measure, grpc_Open, listGreetings, watchGreeting`},
		"no status":                                      {"{ case: a, " + create + ", " + reply + " }", "it needs expectedStatus"},
		"no answer and no error":                         {"{ case: a, " + create + ", expectedStatus: 409 }", "it needs controllerReply, or expectedErrorSubstring for a refusal"},
		"a reply with the status of a refusal":           {"{ case: a, " + create + ", " + reply + ", expectedStatus: 409 }", "controllerReply is present and expectedStatus is 409"},
		"a reply with another status of success":         {"{ case: a, " + create + ", " + reply + ", expectedStatus: 200 }", "createGreeting answers 201, not 200"},
		"a refusal with the status of a success":         {"{ case: a, " + create + ", expectedStatus: 201, expectedErrorSubstring: x }", "expectedStatus is 201 and the case has no controllerReply"},
		"a status without an error":                      {"{ case: a, " + create + ", expectedStatus: 418, expectedErrorSubstring: x }", "expectedStatus 418 belongs to no kind of an error"},
		"an unknown error":                               {"{ case: a, " + create + ", expectedStatus: 409, expectedError: Conflict, expectedErrorSubstring: x }", `expectedError "Conflict" is no kind of an error`},
		"an error with another status":                   {"{ case: a, " + create + ", expectedStatus: 409, expectedError: NotFound, expectedErrorSubstring: x }", "expectedError NotFound answers 404 and expectedStatus is 409"},
		"a reply beside an error":                        {"{ case: a, " + create + ", " + reply + ", expectedStatus: 201, expectedError: NotFound }", "controllerReply and expectedError exclude each other"},
		"an invalid input that the driver accepts":       {"{ case: a, " + create + ", expectedStatus: 422, expectedErrorSubstring: name }", "the driver accepts the input, so the controller refuses it, add expectedError: Invalid"},
		"an error after a refusal of the driver":         {"{ case: a, " + list + ", expectedStatus: 422, expectedError: Invalid, expectedErrorSubstring: name }", `the driver refuses the input before the controller runs, because the query parameter "name" is missing, drop expectedError`},
		"a reply after a refusal of the driver":          {"{ case: a, " + list + ", controllerReply: { greetings: [] }, expectedStatus: 200 }", `the driver refuses the input before the controller runs, because the query parameter "name" is missing, drop controllerReply`},
		"another status after a refusal of the driver":   {"{ case: a, " + list + ", expectedStatus: 404, expectedErrorSubstring: name }", "so expectedStatus is 422, not 404"},
		"a text that no error of the kind can print":     {"{ case: a, " + create + ", expectedStatus: 403, expectedErrorSubstring: closed }", `controllers.yaml has no error of the kind authorization whose message can hold "closed", its messages are "the greeting belongs to another person"`},
		"a kind that no error has":                       {"{ case: a, " + create + ", expectedStatus: 501, expectedErrorSubstring: closed }", "controllers.yaml has no error of the kind notImplemented"},
		"a ticket on an open operation":                  {"{ case: a, " + create + ", bearer: open, " + reply + ", expectedStatus: 201 }", "createGreeting reads no ticket"},
		"a subject without a ticket":                     {"{ case: a, " + count + ", subject: friend, expectedStatus: 401, expectedErrorSubstring: x }", "subject belongs to the ticket in bearer, and bearer is missing"},
		"a reply without a subject":                      {"{ case: a, " + count + ", bearer: open, controllerReply: { id: g1, name: Ada, count: 1 }, expectedStatus: 200 }", "it needs bearer and subject"},
		"a 401 that has two reasons":                     {"{ case: a, " + count + ", bearer: open, expectedStatus: 401, expectedErrorSubstring: x }", "name one in expectedError: Unauthenticated when the ticket is refused, Authentication when the controller refuses"},
		"a refused ticket with a subject":                {"{ case: a, " + count + ", bearer: open, subject: friend, expectedStatus: 401, expectedError: Unauthenticated, expectedErrorSubstring: x }", "a refused ticket has no subject"},
		"a refused ticket on an open operation":          {"{ case: a, " + create + ", expectedStatus: 401, expectedError: Unauthenticated, expectedErrorSubstring: x }", "createGreeting reads no ticket"},
		"a stream without its event":                     {"{ case: a, operation: watchGreeting, input: { greetingId: g1 }, bearer: open, subject: friend, controllerReply: { id: g1, count: 1 }, expectedStatus: 200 }", "it needs expectedBody, the first event of the stream"},
		"a field that the input lacks":                   {"{ case: a, operation: createGreeting, input: { name: Ada, tags: [] }, " + reply + ", expectedStatus: 201 }", `input: the field "mood" has no value`},
		"a field that the document lacks":                {"{ case: a, operation: createGreeting, input: { name: Ada, mood: calm, tags: [], age: 3 }, " + reply + ", expectedStatus: 201 }", `input: no field has the name "age", the fields are mood, name, place, remark, scores, tags`},
		"a field inside a field that the document lacks": {"{ case: a, " + strings.Replace(create, "tags: []", "tags: [], place: { size: 1 }", 1) + ", " + reply + ", expectedStatus: 201 }", `input: place: no field has the name "size", the fields are heights, name`},
		"a text in place of a number":                    {"{ case: a, operation: listGreetings, input: { name: Ada, limit: ten }, controllerReply: { greetings: [] }, expectedStatus: 200 }", "input: limit: it is no integer"},
		"a number in place of a text":                    {"{ case: a, operation: createGreeting, input: { name: 7, mood: calm, tags: [] }, " + reply + ", expectedStatus: 201 }", "input: name: it is no string"},
		"a reply without a field":                        {"{ case: a, " + create + ", controllerReply: { name: Ada }, expectedStatus: 201 }", `controllerReply: the field "greetingId" has no value`},
		"a null that the document lacks":                 {"{ case: a, operation: createGreeting, input: { name: Ada, mood: calm, tags: null }, " + reply + ", expectedStatus: 201 }", "input: tags: it is null"},
		"a status of an rpc":                             {"{ case: a, " + open + ", controllerReply: { host: { name: Ada } }, expectedStatus: 200 }", "an rpc has no expectedStatus"},
		"a body of an rpc":                               {"{ case: a, " + open + ", controllerReply: { host: { name: Ada } }, expectedBody: {} }", "an rpc has no expectedBody, the test compares the reply with controllerReply"},
		"a ticket of an rpc":                             {"{ case: a, " + open + ", controllerReply: { host: { name: Ada } }, bearer: open }", "an rpc has no bearer"},
		"no answer of an rpc":                            {"{ case: a, " + open + " }", "it needs controllerReply or expectedError"},
		"both answers of an rpc":                         {"{ case: a, " + open + ", controllerReply: { host: { name: Ada } }, expectedError: NotFound }", "controllerReply and expectedError exclude each other"},
		"another error after a refusal of the driver":    {"{ case: a, operation: grpc_Open, input: { mood: calm }, expectedError: NotFound }", `the driver refuses the input before the controller runs, because host: the message is missing, so expectedError is Invalid, not NotFound`},
		"a number that a field of an rpc cannot hold":    {"{ case: a, operation: grpc_Measure, input: { small: 2147483648 }, controllerReply: {} }", "input: small: it does not fit into i32"},
	} {
		t.Run(what, func(t *testing.T) {
			content, err := vectorsOf(t, tc.vector)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got  %v\nwant %s\n%s", err, tc.want, content)
			}

			t.Log(err)
		})
	}
}

func TestEachBoundOfTheDocumentStopsAVectorBeforeTheController(t *testing.T) {
	for _, tc := range []struct{ input, broken string }{
		{"{ name: A, mood: calm, tags: [] }", `the bound of the body property "name" is broken`},
		{"{ name: ada, mood: calm, tags: [] }", `the bound of the body property "name" is broken`},
		{"{ name: Ada, mood: calm, tags: [one, longer] }", `the bound of the body property "tags[]" is broken`},
		{"{ name: Ada, mood: wild, tags: [] }", "mood: the value is not one of calm, very-loud"},
	} {
		refused, err := vectorsOf(t, "{ case: a, operation: createGreeting, input: "+tc.input+", expectedStatus: 422, expectedErrorSubstring: x }")
		if err != nil || !strings.Contains(refused, ".expect_create().never();") {
			t.Errorf("the controller still runs for %s: %v\n%s", tc.input, err, refused)
		}

		if _, err := vectorsOf(t, "{ case: a, operation: createGreeting, input: "+tc.input+", controllerReply: { greetingId: g1, name: Ada }, expectedStatus: 201 }"); err == nil || !strings.Contains(err.Error(), tc.broken) {
			t.Errorf("got  %v\nwant %s", err, tc.broken)
		}
	}
}

func TestTwoVectorsWithOneNameAreRefused(t *testing.T) {
	const vector = "{ case: a, operation: grpc_Close, controllerReply: {} }"

	if _, err := vectorsOf(t, vector+"\n  - "+vector); err == nil || !strings.Contains(err.Error(), `vector "a": another vector has the same name`) {
		t.Fatalf("the second name was accepted: %v", err)
	}
}

func TestTwoDriversWithOneOperationAreRefusedWhenAVectorNamesTheOperation(t *testing.T) {
	root := programtest.Copy(t, greeter)

	if err := os.CopyFS(filepath.Join(root, "src/driver/web"), os.DirFS(filepath.Join(root, "src/driver/rest"))); err != nil {
		t.Fatal(err)
	}

	if _, err := programtest.GenerateVectors(t, root); err == nil || !strings.Contains(err.Error(), "createGreeting stands in src/driver/rest and in src/driver/web, one vector tests one driver") {
		t.Fatalf("the operation of two drivers was accepted: %v", err)
	}
}

func TestVectorsWithoutADriverOrInAnotherDirectoryAreRefused(t *testing.T) {
	root := programtest.Copy(t, greeter)

	if _, err := vectorsrust.Generate([]byte("cases: []"), vectorsrust.Options{Service: "greeter", SrcDir: filepath.Join(root, "tests")}); err == nil || !strings.Contains(err.Error(), "the list cases is empty") {
		t.Errorf("an empty list was accepted: %v", err)
	}

	document := []byte(programtest.Read(t, root, vectorsFile))

	if _, err := vectorsrust.Generate(document, vectorsrust.Options{Service: "greeter", SrcDir: filepath.Join(root, "api")}); err == nil || !strings.Contains(err.Error(), "the cell of the vectors is the directory tests beside src, not api, because cargo builds the tests of this directory") {
		t.Errorf("another directory was accepted: %v", err)
	}

	if err := os.RemoveAll(filepath.Join(root, "src/driver")); err != nil {
		t.Fatal(err)
	}

	if _, err := programtest.GenerateVectors(t, root); err == nil || !strings.Contains(err.Error(), "src/driver holds no cell of the kind rest, grpc or udp") {
		t.Errorf("a program without a driver was accepted: %v", err)
	}
}

func TestOnlyTheVectorsOfAnOperationWithoutATicketLeaveTheLoginOut(t *testing.T) {
	const vector = "{ case: a, operation: grpc_Close, controllerReply: {} }"

	content, err := vectorsOf(t, vector)
	if err != nil {
		t.Fatal(err)
	}

	for _, unwanted := range []string{"HttpDriver", "TicketVerifier", "tower", "GreetingController"} {
		if strings.Contains(content, unwanted) {
			t.Errorf("a vector of an rpc brings %s\n%s", unwanted, content)
		}
	}
}
