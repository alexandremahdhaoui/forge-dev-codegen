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

package grpcrust_test

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/grpcrust"
)

const helloProto = `
syntax = "proto3";

package sample.hello.v1;

service Hello {
  rpc Ping(PingRequest) returns (PingReply);
}

message PingRequest {
  string message = 1;
  uint64 count = 2;
}

message PingReply {
  string message = 1;
  uint64 count = 2;
}
`

func TestParsingTheHelloProtoReadsThePackageMessagesAndService(t *testing.T) {
	spec, err := grpcrust.Parse([]byte(helloProto))
	if err != nil {
		t.Fatalf("parsing: %v", err)
	}

	if spec.Package != "sample.hello.v1" {
		t.Fatalf("package = %q, want %q", spec.Package, "sample.hello.v1")
	}

	if len(spec.Messages) != 2 {
		t.Fatalf("got %d messages, want 2", len(spec.Messages))
	}

	if len(spec.Services) != 1 {
		t.Fatalf("got %d services, want 1", len(spec.Services))
	}

	svc := spec.Services[0]
	if svc.Name != "Hello" {
		t.Fatalf("service name = %q, want %q", svc.Name, "Hello")
	}

	if len(svc.Rpcs) != 1 {
		t.Fatalf("got %d rpcs, want 1", len(svc.Rpcs))
	}

	rpc := svc.Rpcs[0]
	if rpc.Name != "Ping" || rpc.Request != "PingRequest" || rpc.Response != "PingReply" {
		t.Fatalf("rpc = %+v, want Ping(PingRequest) returns (PingReply)", rpc)
	}

	for _, m := range spec.Messages {
		if len(m.Fields) != 2 {
			t.Fatalf("message %q has %d fields, want 2", m.Name, len(m.Fields))
		}

		if m.Fields[0].Name != "message" || m.Fields[0].Scalar != "string" {
			t.Fatalf("message %q field 0 = %+v, want string message", m.Name, m.Fields[0])
		}

		if m.Fields[1].Name != "count" || m.Fields[1].Scalar != "uint64" {
			t.Fatalf("message %q field 1 = %+v, want uint64 count", m.Name, m.Fields[1])
		}
	}
}

func TestParsingAMessageFieldReferencingAnotherMessageMarksItAMessageKindField(t *testing.T) {
	const doc = `
syntax = "proto3";

package demo;

message Address {
  string city = 1;
}

message Player {
  string name = 1;
  Address home = 2;
}

service Players {
  rpc GetPlayer(Player) returns (Player);
}
`

	spec, err := grpcrust.Parse([]byte(doc))
	if err != nil {
		t.Fatalf("parsing: %v", err)
	}

	var player grpcrust.Message

	for _, m := range spec.Messages {
		if m.Name == "Player" {
			player = m
		}
	}

	if len(player.Fields) != 2 {
		t.Fatalf("Player has %d fields, want 2", len(player.Fields))
	}

	home := player.Fields[1]
	if home.Kind != grpcrust.FieldMessage || home.Message != "Address" {
		t.Fatalf("home field = %+v, want a message field referencing Address", home)
	}
}

func TestARepeatedScalarAndARepeatedMessageKeepTheirKindAndAreMarkedRepeated(t *testing.T) {
	spec, err := grpcrust.Parse([]byte(rosterProto))
	if err != nil {
		t.Fatalf("parsing: %v", err)
	}

	fields := map[string]grpcrust.Field{}

	for _, m := range spec.Messages {
		for _, f := range m.Fields {
			fields[m.Name+"."+f.Name] = f
		}
	}

	ids := fields["ListRequest.ids"]
	if ids.Kind != grpcrust.FieldScalar || ids.Scalar != "string" || !ids.Repeated {
		t.Fatalf("ids = %+v, want a repeated string scalar", ids)
	}

	entries := fields["ListReply.entries"]
	if entries.Kind != grpcrust.FieldMessage || entries.Message != "Entry" || !entries.Repeated {
		t.Fatalf("entries = %+v, want a repeated Entry message", entries)
	}

	if fields["Entry.id"].Repeated {
		t.Fatalf("Entry.id = %+v, want a singular field", fields["Entry.id"])
	}
}

func TestAProtoThatBreaksTheSupportedSubsetIsRefused(t *testing.T) {
	tests := []struct {
		name string
		doc  string
		want string
	}{
		{
			name: "an import is refused",
			doc: `
syntax = "proto3";
package demo;
import "other.proto";
service S {
  rpc Do(Empty) returns (Empty);
}
message Empty {}
`,
			want: "import is not supported",
		},
		{
			name: "an option is refused",
			doc: `
syntax = "proto3";
package demo;
option go_package = "demo";
message Empty {}
`,
			want: "option is not supported",
		},
		{
			name: "an option of a field is refused, because it can hold a rule that no code checks",
			doc: `
syntax = "proto3";
package demo;
message Empty { int32 count = 1 [(validate.rules).int32.gt = 0]; }
`,
			want: `parsing field "count" of message "Empty": options in square brackets are not supported, the engine checks no rule of a field`,
		},
		{
			name: "an enum is refused",
			doc: `
syntax = "proto3";
package demo;
enum Kind { UNKNOWN = 0; }
`,
			want: "enum is not supported",
		},
		{
			name: "a streaming rpc is refused",
			doc: `
syntax = "proto3";
package demo;
message Empty {}
service S {
  rpc Do(stream Empty) returns (Empty);
}
`,
			want: "streaming is not supported",
		},
		{
			name: "a nested message is refused",
			doc: `
syntax = "proto3";
package demo;
message Outer {
  message Inner {
    string a = 1;
  }
}
`,
			want: "nested messages are not supported",
		},
		{
			name: "a field repeated twice is refused by name",
			doc: `
syntax = "proto3";
package demo;
message Group {
  repeated repeated string names = 1;
}
`,
			want: "repeated repeated is not supported",
		},
		{
			name: "a repeated map field is refused by name",
			doc: `
syntax = "proto3";
package demo;
message Group {
  repeated map<string, string> tags = 1;
}
`,
			want: "map fields are not supported",
		},
		{
			name: "a oneof is refused",
			doc: `
syntax = "proto3";
package demo;
message Group {
  oneof choice {
    string a = 1;
  }
}
`,
			want: "oneof is not supported",
		},
		{
			name: "a map field is refused",
			doc: `
syntax = "proto3";
package demo;
message Group {
  map<string, string> tags = 1;
}
`,
			want: "map fields are not supported",
		},
		{
			name: "a qualified field type is refused",
			doc: `
syntax = "proto3";
package demo;
message Group {
  google.protobuf.Timestamp at = 1;
}
`,
			want: "qualified field type",
		},
		{
			name: "an undefined message reference is refused",
			doc: `
syntax = "proto3";
package demo;
service S {
  rpc Do(Missing) returns (Missing);
}
`,
			want: "undefined message",
		},
		{
			name: "a non proto3 syntax is refused",
			doc: `
syntax = "proto2";
package demo;
message Empty {}
`,
			want: `only syntax "proto3" is supported`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := grpcrust.Parse([]byte(tt.doc))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("want an error containing %q, got %v", tt.want, err)
			}
		})
	}
}

func TestABrokenProtoDocumentIsRefusedNamingTheTextThatNoRuleReads(t *testing.T) {
	const head = "syntax = \"proto3\";\npackage demo;\nmessage Empty {}\n"

	for doc, want := range map[string]string{
		head + "?":                                                  `unexpected character "?"`,
		head + "\"open":                                             "unterminated string literal",
		head + "= 1;":                                               `unexpected token "=" at the top level`,
		head + "extend":                                             "extend is not supported",
		head + "group":                                              `unexpected top level declaration "group"`,
		head + "message":                                            "unexpected end of input",
		head + "message { }":                                        `expected an identifier, got "{"`,
		head + "message Open ( )":                                   `expected "{", got "("`,
		head + "message Open {":                                     `parsing message "Open": unterminated message body`,
		head + "message Open { = 1; }":                              `parsing message "Open": expected a field type, got "="`,
		head + "message Open { repeated 1 = 1; }":                   `parsing message "Open": expected a field type after repeated, got "1"`,
		head + "message Open { enum Kind { A = 0; } }":              `parsing message "Open": nested enums are not supported`,
		head + "message Open { reserved 1; }":                       `parsing message "Open": reserved is not supported`,
		head + "message Open { string a = b; }":                     `parsing field "a" of message "Open": expected a field number, got "b"`,
		head + "message Open { Missing a = 1; }":                    `reading message "Open": field "a" references undefined message "Missing"`,
		head + "service S {":                                        `parsing service "S": unterminated service body`,
		head + "service S { call Do(Empty) returns (Empty); }":      `parsing service "S": expected rpc, got "call"`,
		head + "service S { rpc Do(Empty) gives (Empty); }":         `parsing rpc "Do" of service "S": expected returns, got "gives"`,
		head + "service S { rpc Do(1) returns (Empty); }":           `parsing rpc "Do" of service "S": expected a message type, got "1"`,
		head + "service S { rpc Do(other.Empty) returns (Empty); }": `parsing rpc "Do" of service "S": qualified type "other" is not supported`,
		head + "service S { rpc Do(Empty) returns (Empty)":          "unexpected end of input in an rpc declaration",
		head + "service S { rpc Do(Empty) returns (Empty) = 1; }":   `expected ; or {} after an rpc declaration, got "="`,
		head + "service S { rpc Do(Empty) returns (Missing); }":     `reading service "S": rpc "Do" references undefined message "Missing"`,

		head + "service S { rpc Do(Empty) returns (Empty) { option deprecated = true; } }":                `parsing rpc "Do" of service "S": the option "deprecated" is not supported, the one option of an rpc is idempotency_level`,
		head + "service S { rpc Do(Empty) returns (Empty) { option idempotency_level = IDEMPOTENT; } }":   `parsing rpc "Do" of service "S": idempotency_level is "IDEMPOTENT", the engine reads only NO_SIDE_EFFECTS, which marks an rpc that only reads`,
		head + "service S { rpc Do(Empty) returns (Empty) { deadline = 1; } }":                            `parsing rpc "Do" of service "S": expected option or }, got "deadline"`,
		head + "service S { rpc Do(Empty) returns (Empty) { option idempotency_level = NO_SIDE_EFFECTS }": `expected ";", got "}"`,
	} {
		if _, err := grpcrust.Parse([]byte(doc)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q\n got %v\nwant %s", strings.TrimPrefix(doc, head), err, want)
		}
	}
}

func TestASelfReferencingMessageIsRefusedAsACycle(t *testing.T) {
	const doc = `
syntax = "proto3";
package demo;
message Node {
  string name = 1;
  Node next = 2;
}
`

	_, err := grpcrust.Parse([]byte(doc))
	if err == nil || !strings.Contains(err.Error(), "Node") || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("want a cycle error naming Node, got %v", err)
	}
}

func TestAMessageCycleThroughTwoMessagesIsRefused(t *testing.T) {
	const doc = `
syntax = "proto3";
package demo;
message A {
  B b = 1;
}
message B {
  A a = 1;
}
`

	_, err := grpcrust.Parse([]byte(doc))
	if err == nil || !strings.Contains(err.Error(), "cycle") || !strings.Contains(err.Error(), "A") || !strings.Contains(err.Error(), "B") {
		t.Fatalf("want a cycle error naming A and B, got %v", err)
	}
}

func TestADuplicateMessageNameIsRefused(t *testing.T) {
	const doc = `
syntax = "proto3";
package demo;
message Empty {}
message Empty {}
`

	_, err := grpcrust.Parse([]byte(doc))
	if err == nil || !strings.Contains(err.Error(), `message "Empty" is declared more than once`) {
		t.Fatalf("want a duplicate message error, got %v", err)
	}
}

func TestADuplicateRpcNameIsRefused(t *testing.T) {
	const doc = `
syntax = "proto3";
package demo;
message Empty {}
service S {
  rpc Do(Empty) returns (Empty);
  rpc Do(Empty) returns (Empty);
}
`

	_, err := grpcrust.Parse([]byte(doc))
	if err == nil || !strings.Contains(err.Error(), `rpc "Do" is declared more than once`) {
		t.Fatalf("want a duplicate rpc error, got %v", err)
	}
}

func TestADuplicateFieldNumberInOneMessageIsRefused(t *testing.T) {
	const doc = `
syntax = "proto3";
package demo;
message Group {
  string a = 1;
  string b = 1;
}
`

	_, err := grpcrust.Parse([]byte(doc))
	if err == nil || !strings.Contains(err.Error(), `field "a" and field "b" both use field number 1`) {
		t.Fatalf("want a duplicate field number error, got %v", err)
	}
}

func TestAFieldNumberZeroIsRefused(t *testing.T) {
	const doc = `
syntax = "proto3";
package demo;
message Group {
  string a = 0;
}
`

	_, err := grpcrust.Parse([]byte(doc))
	if err == nil || !strings.Contains(err.Error(), "field number 0") {
		t.Fatalf("want a field number 0 error, got %v", err)
	}
}

const rosterProto = `
syntax = "proto3";

package sample.roster.v1;

service Roster {
  rpc List(ListRequest) returns (ListReply);
  rpc Forget(ForgetRequest) returns (ForgetReply);
}

message ForgetRequest {
  string id = 1;
}

message ForgetReply {}

message ListRequest {
  repeated string ids = 1;
}

message ListReply {
  repeated Entry entries = 1;
}

message Entry {
  string id = 1;
  uint64 seen = 2;
}
`
