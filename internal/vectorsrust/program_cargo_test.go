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

package vectorsrust_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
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

const (
	greet     = "operation: createGreeting\ninput:\n  name: Ada\n  mood: calm"
	create    = greet + "\n  tags: []"
	list      = "operation: listGreetings"
	count     = "operation: countGreeting\ninput:\n  greetingId: g1\n  step: 1"
	greeted   = "controllerReply:\n  greetingId: g1\n  name: Ada"
	noneFound = "controllerReply:\n  greetings: []"
	host      = "operation: grpc_Open\ninput:\n  host:\n    name: Ada"
	open      = host + "\n  mood: calm"
	opened    = "controllerReply:\n  host:\n    name: Ada"
	closes    = "operation: grpc_Close\ncontrollerReply: {}"
	noReply   = "controllerReply: {}"
	anyText   = "expectedErrorSubstring: x"
	friend    = "bearer: open\nsubject: friend"
)

func vector(parts ...string) string {
	return "case: a\n" + strings.Join(parts, "\n")
}

func casesList(vectors ...string) string {
	list := "cases:\n"
	for _, vector := range vectors {
		list += "  - " + strings.ReplaceAll(vector, "\n", "\n    ") + "\n"
	}

	return list
}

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

	programtest.CheckLayers(t, root)

	for name, wrong := range map[string]struct{ file, old, replacement string }{
		"a_greeting_with_every_field_reaches_the_controller":           {"src/driver/rest/mod.rs", "tags: body.tags", "tags: body.tags.into_iter().skip(1).collect()"},
		"a_wrong_input_without_a_ticket_is_refused_for_the_ticket":     {"src/driver/rest/mod.rs", "authenticate(state, &parts.headers).map(Self)", "authenticate(state, &parts.headers).map(Self).map_err(|rejection| Rejection { status: StatusCode::BAD_REQUEST, ..rejection })"},
		"a_call_with_an_unknown_ticket_is_refused":                     {"src/driver/rest/mod.rs", "if !answer.is_standard {", "if answer.is_standard {"},
		"a_call_without_a_ticket_is_refused":                           {"src/driver/rest/mod.rs", `standard_error(StatusCode::UNAUTHORIZED, "Unauthorized")`, `own_error(StatusCode::UNAUTHORIZED, "unauthorized", "Unauthorized", String::new())`},
		"a_page_holds_each_greeting":                                   {"src/driver/rest/mod.rs", `found.text_in(&query, "after"`, `found.text_in(&query, "before"`},
		"a_ticket_gives_its_subject_to_the_controller":                 {"src/driver/rest/mod.rs", "Some(token)", `Some("other")`},
		"a_greeting_with_the_smallest_input_reaches_the_controller":    {"tests/zz_generated_vectors.rs", "9d0d5c6a-4f1e-4b2f-8a3d-7c5e1b2a9f40", "9d0d5c6a-4f1e-4b2f-8a3d-7c5e1b2a9f4g"},
		"grpc_every_scalar_comes_back":                                 {"src/driver/grpc/mod.rs", "flag: message.flag", "flag: !message.flag"},
		"grpc_a_refusal_keeps_its_code":                                {"src/driver/grpc/mod.rs", "404 => tonic::Code::NotFound", "404 => tonic::Code::Internal"},
		"grpc_a_missing_message_is_refused_before_the_controller_runs": {"src/driver/grpc/mod.rs", `"requestNotValid"`, `"nameIsRefused"`},
	} {
		right := programtest.Read(t, root, wrong.file)
		programtest.Change(t, root, wrong.file, wrong.old, wrong.replacement)

		out, err := programtest.Cargo(t, root, target, "test", "--test", "zz_generated_vectors", "--", "--exact", name)
		if err == nil || !strings.Contains(out, name+" ... FAILED") {
			t.Errorf("the vector %s accepts a wrong driver: %v\n%s", name, err, out)
		}

		programtest.Write(t, root, wrong.file, right)
	}

	for _, vector := range []string{
		vector(closes),
		vector(open, "expectedError: greetingIsUnknown"),
		vector(create, "expectedStatus: 409", "expectedError: nameIsTaken"),
		vector(create, "expectedStatus: 409", "expectedError: nameIsTaken", "expectedErrorSubstring: Ada"),
		vector(count, "expectedStatus: 401", "expectedError: unauthorized"),
		vector(list, "expectedStatus: 400", "expectedError: requestNotValid", "expectedErrorSubstring: The value name is required."),
	} {
		programtest.Write(t, root, vectorsFile, casesList(vector))

		files, err := programtest.GenerateVectors(t, root)
		if err != nil {
			t.Fatal(err)
		}

		content := files["tests/"+vectorsrust.VectorsFile]
		if !strings.HasPrefix(content, "// Code generated by vectors-rust (forge-dev-codegen). DO NOT EDIT.\n") {
			t.Errorf("the file has no header\n%s", content)
		}

		programtest.Write(t, root, "tests/"+vectorsrust.VectorsFile, content)

		if out, err := programtest.Cargo(t, root, target, "clippy", "--tests", "--", "-D", "warnings"); err != nil {
			t.Errorf("a file with only the vector %s does not compile without a warning: %v\n%s", vector, err, out)
		}
	}
}

func vectorsOf(t *testing.T, vectors ...string) (string, error) {
	t.Helper()

	root := programtest.Copy(t, greeter)
	programtest.Write(t, root, vectorsFile, casesList(vectors...))

	files, err := programtest.GenerateVectors(t, root)

	return files["tests/"+vectorsrust.VectorsFile], err
}

func TestAVectorThatCannotHappenIsRefusedByName(t *testing.T) {
	for what, tc := range map[string]struct{ vector, want string }{
		"no name":                                        {create, "vector 1 has no case, the key case names the test"},
		"a name that Rust cannot spell":                  {"case: a-b\n" + create, `vector "a-b": the name gives no function of Rust`},
		"an unknown key":                                 {vector(create, "seed: 1"), `vector "a": unknown key "seed"`},
		"no operation":                                   {"case: a", `vector "a": it has no operation`},
		"an operation that no driver serves":             {vector("operation: grpc_Fly"), `vector "a": no driver serves grpc_Fly, the operations are countGreeting, createGreeting, dropGreeting, grpc_Close, grpc_List, grpc_Measure, grpc_Open, listGreetings, watchGreeting`},
		"no status":                                      {vector(create, greeted), "it needs expectedStatus"},
		"no answer and no error":                         {vector(create, "expectedStatus: 409"), "it needs controllerReply, or expectedError for a refusal"},
		"a reply with the status of a refusal":           {vector(create, greeted, "expectedStatus: 409"), "controllerReply is present and expectedStatus is 409"},
		"a reply with another status of success":         {vector(create, greeted, "expectedStatus: 200"), "createGreeting answers 201, not 200"},
		"a refusal with the status of a success":         {vector(create, "expectedStatus: 201", "expectedError: nameIsTaken"), "expectedStatus is 201 and the case has no controllerReply"},
		"a text without an error":                        {vector(create, "expectedStatus: 409", anyText), "it needs controllerReply, or expectedError for a refusal"},
		"an unknown error":                               {vector(create, "expectedStatus: 409", "expectedError: conflict", anyText), `expectedError "conflict" is no error of controllers.yaml and no error of the driver, the errors are callerIsUnknown, callsAreTooMany, greetingIsOfAnother, greetingIsUnknown, nameIsRefused, nameIsTaken, requestNotValid, unauthorized`},
		"an error with another status":                   {vector(create, "expectedStatus: 409", "expectedError: greetingIsUnknown", anyText), "expectedError greetingIsUnknown answers 404 and expectedStatus is 409"},
		"a reply beside an error":                        {vector(create, greeted, "expectedStatus: 201", "expectedError: greetingIsUnknown"), "controllerReply and expectedError exclude each other"},
		"an invalid input that the driver accepts":       {vector(create, "expectedStatus: 400", "expectedError: requestNotValid"), "the driver accepts the input, so expectedError names an error below errors in controllers.yaml, not requestNotValid"},
		"an error after a refusal of the driver":         {vector(list, "expectedStatus: 422", "expectedError: nameIsRefused", "expectedErrorSubstring: name"), `the driver refuses the input before the controller runs, because the query parameter "name" is missing, so expectedError is requestNotValid, not nameIsRefused`},
		"a reply after a refusal of the driver":          {vector(list, noneFound, "expectedStatus: 200"), `the driver refuses the input before the controller runs, because the query parameter "name" is missing, drop controllerReply`},
		"another status after a refusal of the driver":   {vector(list, "expectedStatus: 404", "expectedError: requestNotValid"), "expectedError requestNotValid answers 400 and expectedStatus is 404"},
		"a text that the error cannot print":             {vector(create, "expectedStatus: 403", "expectedError: greetingIsOfAnother", "expectedErrorSubstring: closed"), `the message "the greeting belongs to another person" of the error greetingIsOfAnother cannot hold "closed"`},
		"a ticket on an open operation":                  {vector(create, "bearer: open", greeted, "expectedStatus: 201"), "createGreeting reads no ticket"},
		"a subject without a ticket":                     {vector(count, "subject: friend", "expectedStatus: 401", "expectedError: callerIsUnknown"), "subject belongs to the ticket in bearer, and bearer is missing"},
		"a reply without a subject":                      {vector(count, "bearer: open", "controllerReply:\n  id: g1\n  name: Ada\n  count: 1", "expectedStatus: 200"), "it needs bearer and subject"},
		"a text of a standard error":                     {vector(count, "expectedStatus: 401", "expectedError: unauthorized", anyText), "the standard error unauthorized has no text of its own, drop expectedErrorSubstring"},
		"a refused ticket with a subject":                {vector(count, friend, "expectedStatus: 401", "expectedError: unauthorized"), "a refused ticket has no subject"},
		"a refused ticket on an open operation":          {vector(create, "expectedStatus: 401", "expectedError: unauthorized"), "createGreeting reads no ticket"},
		"a stream without its event":                     {vector("operation: watchGreeting\ninput:\n  greetingId: g1", friend, "controllerReply:\n  id: g1\n  count: 1", "expectedStatus: 200"), "it needs expectedBody, the first event of the stream"},
		"a field that the input lacks":                   {vector("operation: createGreeting\ninput:\n  name: Ada\n  tags: []", greeted, "expectedStatus: 201"), `input: the field "mood" has no value`},
		"a field that the document lacks":                {vector(create, "  age: 3", greeted, "expectedStatus: 201"), `input: no field has the name "age", the fields are guests, mood, name, nicknames, place, remark, scores, tags`},
		"a field inside a field that the document lacks": {vector(create, "  place:\n    size: 1", greeted, "expectedStatus: 201"), `input: place: no field has the name "size", the fields are heights, name`},
		"a text in place of a number":                    {vector(list, "input:\n  name: Ada\n  limit: ten", noneFound, "expectedStatus: 200"), "input: limit: it is no integer"},
		"a number in place of a text":                    {vector("operation: createGreeting\ninput:\n  name: 7\n  mood: calm\n  tags: []", greeted, "expectedStatus: 201"), "input: name: it is no string"},
		"a reply without a field":                        {vector(create, "controllerReply:\n  name: Ada", "expectedStatus: 201"), `controllerReply: the field "greetingId" has no value`},
		"a null that the document lacks":                 {vector(greet, "  tags: null", greeted, "expectedStatus: 201"), "input: tags: it is null"},
		"a status of an rpc":                             {vector(open, opened, "expectedStatus: 200"), "an rpc has no expectedStatus"},
		"a body of an rpc":                               {vector(open, opened, "expectedBody: {}"), "an rpc has no expectedBody, the test compares the reply with controllerReply"},
		"a ticket of an rpc":                             {vector(open, opened, "bearer: open"), "an rpc has no bearer"},
		"no answer of an rpc":                            {vector(open), "it needs controllerReply or expectedError"},
		"both answers of an rpc":                         {vector(open, opened, "expectedError: greetingIsUnknown"), "controllerReply and expectedError exclude each other"},
		"another error after a refusal of the driver":    {vector("operation: grpc_Open\ninput:\n  mood: calm", "expectedError: greetingIsUnknown"), `the driver refuses the input before the controller runs, because host: the message is missing, so expectedError is requestNotValid, not greetingIsUnknown`},
		"an unknown error beside a wrong input":          {vector(list, "expectedStatus: 400", "expectedError: conflict", "expectedErrorSubstring: name"), `expectedError "conflict" is no error of controllers.yaml`},
		"an rpc that the driver accepts":                 {vector(open, "expectedError: requestNotValid"), "the driver accepts the input, so expectedError names an error below errors"},
		"a text in place of a list":                      {vector(greet, "  tags: one", greeted, "expectedStatus: 201"), "input: tags: it is no list"},
		"a number in a list of texts":                    {vector(greet, "  tags:\n    - one\n    - 7", greeted, "expectedStatus: 201"), "input: tags: entry 2: it is no string"},
		"a null in a list of texts":                      {vector(greet, "  tags:\n    - null", greeted, "expectedStatus: 201"), "input: tags: entry 1: it is null"},
		"a text in place of an object":                   {vector(create, "  place: Hill", greeted, "expectedStatus: 201"), "input: place: it is no object"},
		"a message in place of a list in an rpc":         {vector(host, "  guests:\n    name: Bob", noReply), "input: guests: it is no list"},
		"a text in a list of messages in an rpc":         {vector(host, "  guests:\n    - Bob", noReply), "input: guests: entry 1: it is no object"},
		"a null in a list of an rpc":                     {vector(host, "  guests:\n    - null", noReply), "input: guests: entry 1: it is null"},
		"a text in place of a message in an rpc":         {vector("operation: grpc_Open\ninput:\n  host: Ada", noReply), "input: host: it is no object"},
		"a number that a field of an rpc cannot hold":    {vector("operation: grpc_Measure\ninput:\n  small: 2147483648", noReply), "input: small: it does not fit into i32"},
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
	type operation struct{ request, method, success string }

	const refusal = "expectedStatus: 400\nexpectedError: requestNotValid"

	creates := operation{"operation: createGreeting\ninput:", "create", greeted + "\nexpectedStatus: 201"}
	lists := operation{list + "\ninput:", "list", noneFound + "\nexpectedStatus: 200"}
	drops := operation{friend + "\noperation: dropGreeting\ninput:", "remove", noReply + "\nexpectedStatus: 204"}

	for _, tc := range []struct {
		operation
		input, broken string
	}{
		{creates, "  name: A\n  mood: calm\n  tags: []", `the bound of the body property "name" is broken`},
		{creates, "  name: ada\n  mood: calm\n  tags: []", `the bound of the body property "name" is broken`},
		{creates, "  name: Ada\n  mood: calm\n  tags:\n    - one\n    - longer", `the bound of the body property "tags[]" is broken`},
		{creates, "  name: Ada\n  mood: calm\n  tags:\n    - ' one  '", `the bound of the body property "tags[]" is broken`},
		{creates, "  name: Ada\n  mood: calm\n  tags: []\n  guests:\n    - name: Bob\n    - name: C", `the bound of the body property "guests[].name" is broken`},
		{creates, "  name: A\n  mood: calm\n  tags:\n    - longer", `the bound of the body property "name" is broken and the bound of the body property "tags[]" is broken`},
		{creates, "  name: Ada\n  mood: wild\n  tags: []", "mood: the value is not one of calm, very-loud"},
		{creates, "  name: Ada\n  mood: 'calm '\n  tags: []", "mood: the value is not one of calm, very-loud"},
		{lists, "  name: Ada\n  after: g1000", `the bound of the query parameter "after" is broken`},
		{drops, "  greetingId: g1000", `the bound of the path parameter "greetingId" is broken`},
	} {
		refused, err := vectorsOf(t, vector(tc.request, tc.input, refusal, anyText))
		if err != nil || !strings.Contains(refused, ".expect_"+tc.method+"().never();") {
			t.Errorf("the controller still runs for %s: %v\n%s", tc.input, err, refused)
		}

		if _, err := vectorsOf(t, vector(tc.request, tc.input, tc.success)); err == nil || !strings.Contains(err.Error(), tc.broken) {
			t.Errorf("got  %v\nwant %s", err, tc.broken)
		}
	}
}

func TestTwoVectorsWithOneNameAreRefused(t *testing.T) {
	if _, err := vectorsOf(t, vector(closes), vector(closes)); err == nil || !strings.Contains(err.Error(), `vector "a": another vector has the same name`) {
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

	if _, err := vectorsrust.Generate(append(slices.Clone(document), "---\nplant: true\n"...), vectorsrust.Options{Service: "greeter", SrcDir: filepath.Join(root, "tests")}); err == nil || !strings.Contains(err.Error(), "a second document after ---") {
		t.Errorf("a second document was accepted: %v", err)
	}

	if _, err := vectorsrust.Generate(document, vectorsrust.Options{Service: "greeter", SrcDir: filepath.Join(root, "api")}); err == nil || !strings.Contains(err.Error(), "the cell of the vectors is the directory tests beside src, not api, because cargo builds the tests of this directory") {
		t.Errorf("another directory was accepted: %v", err)
	}

	if err := os.RemoveAll(filepath.Join(root, "src/driver")); err != nil {
		t.Fatal(err)
	}

	withoutAStatus := regexp.MustCompile(` +httpStatus: \d+\n`).ReplaceAllString(programtest.Read(t, root, callsFile), "")
	programtest.Write(t, root, callsFile, withoutAStatus)

	if _, err := programtest.GenerateVectors(t, root); err == nil || !strings.Contains(err.Error(), "src/driver holds no cell of the kind rest, grpc or udp") {
		t.Errorf("a program without a driver was accepted: %v", err)
	}
}

func TestAMalformedFileAndAWrongNameOfTheServiceAreRefused(t *testing.T) {
	right := casesList(vector(closes))
	directory := filepath.Join(programtest.Copy(t, greeter), "tests")

	for what, tc := range map[string]struct{ document, service, want string }{
		"no YAML":               {"cases: [", "greeter", "parsing the vectors"},
		"a key twice":           {right + right, "greeter", "parsing the vectors"},
		"another key":           {right + "seeds: []", "greeter", `reading the vectors: unknown key "seeds"`},
		"no list":               {"cases:\n  a: b", "greeter", "reading the vectors"},
		"no name of a service":  {right, "", `the name "" gives no crate of Rust`},
		"a name with a slash":   {right, "a/b", `the name "a/b" gives no crate of Rust`},
		"a word with a meaning": {right, "crate", `the name "crate" gives no crate of Rust`},
	} {
		_, err := vectorsrust.Generate([]byte(tc.document), vectorsrust.Options{Service: tc.service, SrcDir: directory})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %s", what, err, tc.want)
		}
	}
}

func TestOnlyTheVectorsOfAnOperationWithoutATicketLeaveTheLoginOut(t *testing.T) {
	content, err := vectorsOf(t, vector(closes))
	if err != nil {
		t.Fatal(err)
	}

	for _, unwanted := range []string{"HttpDriver", "TicketVerifier", "tower", "GreetingController"} {
		if strings.Contains(content, unwanted) {
			t.Errorf("a vector of an rpc brings %s\n%s", unwanted, content)
		}
	}
}
