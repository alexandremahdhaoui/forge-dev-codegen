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

package hexrust_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/surface"
)

const (
	specFile   = "controllers.yaml"
	wiringFile = "wiring.yaml"
	linesFile  = "src/driver/lines/zz_generated_cell.yaml"
	clientFile = "src/adapter/identity_client/zz_generated_cell.yaml"
)

func TestASecondDocumentInAFileOfTheRootIsRefused(t *testing.T) {
	for _, file := range []string{specFile, wiringFile} {
		root := copyOfTheProgram(t)
		programtest.Write(t, root, file, programtest.Read(t, root, file)+"---\nplant: true\n")

		if _, err := generate(t, root, cellsOfTheProgram...); err == nil || !strings.Contains(err.Error(), "the file holds a second document after ---, one file is one document") {
			t.Errorf("%s with a second document gives %v", file, err)
		}
	}
}

func TestNoErrorOfAProgramTakesTheNameOfAFunctionThatTheGeneratorWrites(t *testing.T) {
	const declared = "function_of_the_author"

	root := copyOfTheProgram(t)
	programtest.Set(t, root, specFile, "errors functionOfTheAuthor", "message: the text")

	files, err := generate(t, root, cellsOfTheProgram...)
	if err != nil {
		t.Fatal(err)
	}

	written := map[string]bool{}

	for _, block := range regexp.MustCompile(`(?ms)^impl.* ControllerError \{$.*?^\}$`).FindAllString(files["src/controller/zz_generated_controller_error.rs"], -1) {
		for _, function := range regexp.MustCompile(`(?m)^    (?:pub )?(?:pub\(\w+\) )?fn (\w+)`).FindAllStringSubmatch(block, -1) {
			written[function[1]] = true
		}
	}

	if !written[declared] || !written["login_refused"] || !written["with_hidden"] || !written["from"] {
		t.Fatalf("the test finds only the functions %v", written)
	}

	for name := range written {
		word := surface.Camel(name)
		if name == declared || strings.Contains(programtest.Read(t, root, specFile), "\n  "+word+":\n") {
			continue
		}

		changed := copyOfTheProgram(t)
		programtest.Set(t, changed, specFile, "errors "+word, "message: the text")

		if _, err := generate(t, changed, cellsOfTheProgram...); err == nil || !strings.Contains(err.Error(), "the name is reserved, the generator writes the function "+name) {
			t.Errorf("an error with the name %s gives %v", word, err)
		}
	}
}

func TestTwoOwnersOfOneKeyAreRefusedByName(t *testing.T) {
	root := copyOfTheProgram(t)
	programtest.Set(t, root, clientFile, "provides adapters 0", "name: driver\ntype: IdentityWordClient\nmodule: adapter::identity_client\nimplements: IdentityClient\nconfig:\n  lines:\n    type: string\n    required: true\n  time_limit:\n    type: duration\n    wiring: timeLimit")
	programtest.Set(t, root, wiringFile, "ports IdentityClient", "adapters:\n  driver:\n    adapterPolicy:\n      defaultOperation:\n        timeLimit: 5s")

	const want = `both spell the config key "driver_lines", rename one so each key has one owner`
	if _, err := generate(t, root, cellsOfTheProgram...); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("the error is %v, want %s", err, want)
	}
}

func TestAMistakeOfTheRootIsRefusedByName(t *testing.T) {
	const (
		login    = "login spec client"
		calls    = "provides drivers 0 calls"
		port     = "provides ports 0"
		adapter  = "provides adapters 0"
		endpoint = adapter + " config endpoint"

		policy    = "ports.IdentityClient.adapters.identity_client.adapterPolicy.defaultOperation"
		operation = "ports IdentityClient adapters identity_client adapterPolicy defaultOperation"
		timeLimit = operation + " timeLimit"

		openRequests = "provides drivers 0 config open_requests"
		limited      = "type: integer\nwiring: openRequests"
	)

	for name, c := range map[string]struct{ file, at, to, want string }{
		"a missing controllers.yaml":          {specFile, "", "", "has no controllers.yaml, the file stands beside Cargo.toml"},
		"a mistake in controllers.yaml":       {specFile, "stores PassStore row", "Passt", `store "PassStore": its row Passt is not a type with fields`},
		"a setting that nobody uses":          {specFile, "settings spareDir", "type: string\nformat: directory\ndescription: Spare", `setting "spareDir": no port and no default of another setting uses it`},
		"a port that nobody provides":         {specFile, "controllers Friend ports 5", "WorldClient", `controller "Friend": port WorldClient is not declared, and no cell of src/adapter provides it`},
		"a type with the name of a file":      {specFile, "types Run", "a: string", "two declarations of controllers.yaml both give the file src/types/zz_generated_run.rs, rename one of them"},
		"a type with the name of the streams": {specFile, "types EventStream", "a: string", "two declarations of controllers.yaml both give the file src/types/zz_generated_event_stream.rs, rename one of them"},
		"a type with the name of the logs":    {specFile, "types Logs", "a: string", "two declarations of controllers.yaml both give the file src/types/zz_generated_logs.rs, rename one of them"},
		"a type with the name of the ids":     {specFile, "types RequestIds", "a: string", "two declarations of controllers.yaml both give the file src/types/zz_generated_request_ids.rs, rename one of them"},
		"a login through a missing client":    {specFile, login + " port", "WorldClient", `declaring the client adapter of TicketVerifier: port "WorldClient" is provided by no cell, the cells provide IdentityClient`},
		"a login through a missing rpc":       {specFile, login + " rpc", "VerifyAll", `port "IdentityClient" serves no rpc "VerifyAll", it serves VerifyTicket`},
		"a login through a stream":            {clientFile, port + " rpcs 0 stream", "true", `rpc "VerifyTicket" of port "IdentityClient" answers a stream, and a login needs exactly one answer`},
		"an unknown request field":            {specFile, login + " request", "ticket: token", `request field "ticket" is not a field of VerifyTicketRequest, which declares token`},
		"a missing request field":             {specFile, login + " request", "", `request field "token" of VerifyTicketRequest is not mapped, every request field names its source`},
		"an unknown source":                   {specFile, login + " request token", "bearer", `request field "token" maps source "bearer", the sources are token`},
		"a missing field of the subject":      {specFile, login + " reply", "", `Subject field "id" is not mapped from the reply, every Subject field names a reply field`},
		"an unknown reply field":              {specFile, login + " reply id", "account", `reply field "account" is not a field of VerifyTicketReply, which declares account_id, roles`},
		"an unknown field of the subject":     {specFile, login + " reply name", "account_id", `reply maps Subject field "name", which Subject does not declare, Subject declares id`},
		"a subject from a list":               {specFile, login + " reply id", "roles", `Subject field "id" is a String and its reply field "roles" is a Vec<`},
		"a ticket in a number":                {clientFile, port + " rpcs 0 request fields 0 scalar", "uint64", `request field "token" is a u64 and its source "token" is a String`},
		"a default that no adapter has":       {wiringFile, "ports TicketVerifier default", "postgres", `wiring port "TicketVerifier": the default is "postgres", which no cell provides, the cells provide ticket_verifier_client, ticket_verifier_secret`},
		"a port with two adapters":            {wiringFile, "ports TicketVerifier", "", `consumes port "TicketVerifier", the cells provide ticket_verifier_client, ticket_verifier_secret for it and the wiring names no choice`},
		"a port without a default":            {wiringFile, "ports TicketVerifier", "{}", `port "TicketVerifier" is empty, write default to choose one of several adapters, write adapters with the adapterPolicy of an adapter, or write keptEvents for the events of a store`},
		"a store below ports":                 {wiringFile, "ports ChatStore", "default: chat_sqlite", `wiring port "ChatStore": it is a store, and one choice counts for all stores of a domain, so write default below storage.friends`},
		"a storage without a default":         {wiringFile, "storage", "", `wiring the storage of friends: its stores have the adapters memory, sqlite and the wiring names no default, write default: sqlite below storage.friends`},
		"a storage that is empty":             {wiringFile, "storage friends", "{}", `wiring the storage of friends: its stores have the adapters memory, sqlite and the wiring names no default, write default: sqlite below storage.friends`},
		"a storage of an unknown kind":        {wiringFile, "storage friends default", "postgres", `wiring the storage of friends: the default is "postgres", and its stores have the adapters memory, sqlite`},
		"a storage of an unknown domain":      {wiringFile, "storage hotel", "default: sqlite", `wiring the storage: no store of controllers.yaml has the domain "hotel", the domains are friends`},
		"a storage with an unknown key":       {wiringFile, "storage friends path", "a.db", `reading the wiring: unknown key "path", the keys are binary, drivers, envPrefix, injectErrors, main, ports and storage`},
		"a method that changes two domains":   {specFile, "stores PassStore storage", "identity", `controller "Friend": the method accept can change tables of the domains friends with ChatStore and identity with PassStore`},
		"a client without a time limit":       {wiringFile, "ports IdentityClient", "", `adapter "identity_client" of port "IdentityClient" waits for an answer and has no timeLimit. Add a line such as timeLimit: 5s below ` + policy},
		"a time limit in the old place":       {wiringFile, "ports IdentityClient", "timeLimit: 5s", `unknown key "timeLimit" below ports.IdentityClient, write timeLimit below ` + policy},
		"a time limit in both places":         {wiringFile, "ports IdentityClient timeLimit", "5s", `unknown key "timeLimit" below ports.IdentityClient, write timeLimit below ` + policy},
		"an empty time limit in an old place": {wiringFile, "ports IdentityClient", "timeLimit: null", `unknown key "timeLimit" below ports.IdentityClient, write timeLimit below ` + policy},
		"a time limit without a policy":       {wiringFile, "ports IdentityClient adapters identity_client", "timeLimit: 5s", `unknown key "timeLimit", the keys are binary`},
		"a time limit without an operation":   {wiringFile, "ports IdentityClient adapters identity_client adapterPolicy", "timeLimit: 5s", `unknown key "timeLimit", the keys are binary`},
		"another key of an operation":         {wiringFile, operation + " maxConcurrentCalls", "5", `unknown key "maxConcurrentCalls", the keys are binary`},
		"an operation without a key":          {wiringFile, operation, "{}", `adapter "identity_client" of port "IdentityClient": defaultOperation has no value, write a value or remove the key`},
		"an operation without a value":        {wiringFile, operation, "null", `adapter "identity_client" of port "IdentityClient": defaultOperation has no value, write a value or remove the key`},
		"an operation that is a time":         {wiringFile, operation, "5s", `key "` + policy + `" holds a text, it takes a map`},
		"a time limit of zero":                {wiringFile, timeLimit, "0s", `adapter "identity_client" of port "IdentityClient": timeLimit is "0s", write a time of at least 1ms such as 5s or 500ms`},
		"a time limit below zero":             {wiringFile, timeLimit, "-5s", `timeLimit is "-5s", write a time of at least 1ms`},
		"a time limit below one millisecond":  {wiringFile, timeLimit, "10us", `timeLimit is "10us", write a time of at least 1ms`},
		"a time limit with two units":         {wiringFile, timeLimit, "1m30s", `timeLimit is "1m30s", write a time of at least 1ms`},
		"a time limit without a unit":         {wiringFile, timeLimit, "5", `key "` + policy + `.timeLimit" holds a number, it takes a text`},
		"a time limit without a value":        {wiringFile, timeLimit, "null", `adapter "identity_client" of port "IdentityClient": timeLimit has no value, write a value or remove the key`},
		"a time limit of a verifier":          {wiringFile, "ports TicketVerifier adapters", "ticket_verifier_client:\n  adapterPolicy:\n    defaultOperation:\n      timeLimit: 5s", `adapter "ticket_verifier_client" of port "TicketVerifier" waits for no answer, so timeLimit limits nothing, remove defaultOperation`},
		"a limit that the client has not":     {wiringFile, "ports IdentityClient adapters identity_client adapterPolicy maxConcurrentCalls", "5", `adapter "identity_client" of port "IdentityClient" takes no maxConcurrentCalls, remove maxConcurrentCalls`},
		"a limit of calls with a default":     {clientFile, adapter + " config max_concurrent_calls", "type: integer\nwiring: maxConcurrentCalls\ndefault: 5", `config field "max_concurrent_calls" of adapter "identity_client" in cell "identity_client" has wiring: maxConcurrentCalls. The key wiring belongs only to the field kept_events with wiring: keptEvents and type: string and to the field max_concurrent_calls with wiring: maxConcurrentCalls and type: integer and to the field time_limit`},
		"a time limit in an unused port":      {wiringFile, "ports NobodyClient", "adapters:\n  nobody_client:\n    adapterPolicy:\n      defaultOperation:\n        timeLimit: 5s", `wiring port "NobodyClient": no controller and no adapter consumes this port`},
		"a client with a needless default":    {wiringFile, "ports IdentityClient default", "identity_client", `wiring port "IdentityClient": identity_client is its only adapter, so default chooses nothing, remove default`},
		"a time limit with a hidden default":  {clientFile, adapter + " config time_limit default", "2000", `config field "time_limit" of adapter "identity_client" in cell "identity_client" has wiring: timeLimit. The key wiring belongs only to the field kept_events with wiring: keptEvents and type: string and to the field max_concurrent_calls with wiring: maxConcurrentCalls and type: integer and to the field time_limit with wiring: timeLimit and type: duration, and a field with wiring has no default and no required`},
		"a time limit with another name":      {clientFile, adapter + " config time_limit", "=> deadline", `config field "deadline" of adapter "identity_client" in cell "identity_client" has wiring: timeLimit. The key wiring belongs only to the field kept_events with wiring: keptEvents and type: string and to the field max_concurrent_calls`},
		"a server without openRequests":       {linesFile, openRequests, limited, `driver "lines" answers requests and has no openRequests. Add a line such as openRequests: 256 below drivers.lines.limits`},
		"another name for openRequests":       {linesFile, "provides drivers 0 config places", limited, `config field "places" of driver "lines" in cell "lines" has wiring: openRequests. The key wiring belongs only to the field open_requests with wiring: openRequests and type: integer and to the field request_time_limit with wiring: requestTimeLimit and type: duration, and a field with wiring has no default and no required`},
		"a server without requestTimeLimit":   {linesFile, "provides drivers 0 config request_time_limit", "type: duration\nwiring: requestTimeLimit", `driver "lines" answers requests and has no requestTimeLimit. Add a line such as requestTimeLimit: 30s below drivers.lines.limits`},
		"requestTimeLimit without a use":      {wiringFile, "drivers lines limits", "requestTimeLimit: 30s", `driver "lines" answers no HTTP and no gRPC requests, so requestTimeLimit limits nothing, remove requestTimeLimit`},
		"requestTimeLimit of zero":            {wiringFile, "drivers lines limits", "requestTimeLimit: 0s", `driver "lines": requestTimeLimit is "0s", write a time of at least 1ms such as 30s or 500ms`},
		"requestTimeLimit without a unit":     {wiringFile, "drivers lines limits", "requestTimeLimit: 30", `key "drivers.lines.limits.requestTimeLimit" holds a number, it takes a text`},
		"openRequests with a hidden default":  {linesFile, openRequests, limited + "\ndefault: 256", `config field "open_requests" of driver "lines" in cell "lines" has wiring: openRequests. The key wiring belongs only to the field open_requests`},
		"a time limit of a server":            {linesFile, "provides drivers 0 config time_limit", "type: duration\nwiring: timeLimit", `config field "time_limit" of driver "lines" in cell "lines" has wiring: timeLimit. The key wiring belongs only to the field open_requests`},
		"openRequests of an adapter":          {clientFile, adapter + " config open_requests", limited, `config field "open_requests" of adapter "identity_client" in cell "identity_client" has wiring: openRequests. The key wiring belongs only to the field kept_events with wiring: keptEvents and type: string and to the field max_concurrent_calls`},
		"openRequests without a use":          {wiringFile, "drivers lines limits", "openRequests: 256", `driver "lines" answers no HTTP and no gRPC requests, so openRequests limits nothing, remove openRequests`},
		"openRequests of zero":                {wiringFile, "drivers lines limits", "openRequests: 0", `driver "lines": openRequests is 0, write a number from 1 to 4294967295 such as 256`},
		"openRequests below zero":             {wiringFile, "drivers lines limits", "openRequests: -1", `driver "lines": openRequests is -1, write a number from 1 to 4294967295`},
		"openRequests above every number":     {wiringFile, "drivers lines limits", "openRequests: 4294967296", `driver "lines": openRequests is 4294967296, write a number from 1 to 4294967295`},
		"openRequests as a text":              {wiringFile, "drivers lines limits", "openRequests: \"256\"", `key "drivers.lines.limits.openRequests" holds a text, it takes a whole number`},
		"another limit":                       {wiringFile, "drivers lines limits", "requests: 5", `unknown key "requests"`},
		"a port that nothing consumes":        {wiringFile, "ports NobodyStore", "default: a", `wiring port "NobodyStore": no controller and no adapter consumes this port, the consumed ports are ChatEventSubscribe, `},
		"a choice without an alternative":     {wiringFile, "ports Clock", "default: clock_system", `wiring port "Clock": clock_system is its only adapter, so the entry chooses nothing, remove the entry`},
		"an unknown key in the wiring":        {wiringFile, "ports", "=> portz", `reading the wiring: unknown key "portz", the keys are binary, drivers, envPrefix, injectErrors, main, ports and storage`},
		"an injection without a default":      {wiringFile, "injectErrors", "{}", "injectErrors names no default, write default: false"},
		"an injection with another key":       {wiringFile, "injectErrors enabled", "true", `reading the wiring: unknown key "enabled", the keys are binary`},
		"an injection that is on by default":  {wiringFile, "injectErrors default", "true", "injectErrors has default: true, and a program must never fail on request"},
		"an adapter described in the wiring":  {wiringFile, "ports TicketVerifier adapter", "{}", `reading the wiring: unknown key "adapter", the keys are binary, drivers, envPrefix, injectErrors, main, ports and storage, injectErrors has the key default, an entry of storage has the key default, an entry of ports has the keys adapters, default and keptEvents, an entry of adapters has the key adapterPolicy, adapterPolicy has the keys defaultOperation and maxConcurrentCalls, defaultOperation has the key timeLimit`},
		"a wiring without a binary":           {wiringFile, "binary", "", "binary is empty, it names the binary main lands in"},
		"a prefix that is empty":              {wiringFile, "envPrefix", `""`, `reading the wiring: envPrefix is empty, remove the key and binary gives the prefix`},
		"a prefix without a value":            {wiringFile, "envPrefix", "null", `reading the wiring: envPrefix is empty, remove the key and binary gives the prefix`},
		"a prefix in lower case":              {wiringFile, "envPrefix", "golden", `reading the wiring: envPrefix "golden" starts no name of a variable, use capital letters, digits and underscores, and no digit in front`},
		"a prefix with one small letter":      {wiringFile, "envPrefix", "GOLDEn", `envPrefix "GOLDEn" starts no name of a variable`},
		"a prefix with a dash":                {wiringFile, "envPrefix", "MY-NOTES", `envPrefix "MY-NOTES" starts no name of a variable`},
		"a prefix with a digit in front":      {wiringFile, "envPrefix", "9GOLDEN", `envPrefix "9GOLDEN" starts no name of a variable`},
		"a prefix with a line break":          {wiringFile, "envPrefix", `"GOLDEN\n"`, `envPrefix "GOLDEN\n" starts no name of a variable`},
		"a prefix that is a number":           {wiringFile, "envPrefix", "5", `key "envPrefix" holds a number, it takes a text`},
		"a driver that no cell provides":      {wiringFile, "drivers web", "enabled: true", `wiring driver "web": no cell manifest provides a driver with that name, the cells provide lines, spare`},
		"a driver with the name health":       {wiringFile, "drivers health", "enabled: true", `wiring driver "health": hexagonal-rust writes the driver health itself, it answers /healthz and /readyz, so choose another name`},
		"a driver that the wiring forgets":    {wiringFile, "drivers lines", "", `cell "lines" provides driver "lines" and the wiring never names it`},
		"a cell without a generator":          {"src/adapter/identity_client/forge-dev.yaml", "", "", "src/adapter/identity_client/forge-dev.yaml is missing, a listed cell owns its own generator"},
		"a cell that is not built":            {linesFile, "", "", "src/driver/lines/zz_generated_cell.yaml is missing, build the cell before the root"},
		"a cell with another name":            {linesFile, "cell", "line", `its manifest names the cell "line", set layout.cell to "lines"`},
		"a driver cell with a port":           {linesFile, "provides ports", "- trait: Clock\n  module: port::clock", "it provides a port or an adapter, a client is a cell of its own in src/adapter"},
		"a driver cell with a controller":     {linesFile, "provides controllers", "- trait: A", `unknown field "controllers"`},
		"a client cell with a driver":         {clientFile, "provides drivers", "- name: a\n  type: A\n  module: a\n  calls:\n    - Note.read", "it provides a driver, a driver is a cell of its own in src/driver"},
		"a server without an address":         {linesFile, "provides drivers 0 config addr", "", `wiring driver "lines": it listens on TCP and its config has no field addr, a chart reads the port from that address`},
		"a driver without a call":             {linesFile, calls, "[]", `driver "lines" in cell "lines" calls no method of a controller`},
		"a call of an unknown controller":     {linesFile, calls + " 0", "Friends.accept", "controllers.yaml has no controller Friends, the controllers are Friend, Note"},
		"a call of an unknown method":         {linesFile, calls + " 0", "Friend.agree", "controller Friend has no method agree, the methods are accept, dropOldRequests, forget, list, watch"},
		"a server that changes files":         {linesFile, calls + " 5", "Note.write", `wiring driver "lines": it calls Note.write, which changes something, and only a command can show the changes and ask`},
		"a server with half of an answer":     {specFile, "controllers Friend methods list failAfter", "true", `wiring driver "lines": it calls Friend.list, which carries failAfter: true, and only a command gives an answer together with a failure`},
		"two adapters with one name":          {clientFile, adapter + " name", "chat_sqlite", `"identity_client" and "controllers.yaml" both provide the adapter "chat_sqlite", rename one of them`},
		"a required number of an adapter":     {clientFile, endpoint + " type", "integer", `config field "endpoint" of adapter "identity_client" in cell "identity_client" is required and of type "integer"`},
		"a secret with a default":             {clientFile, endpoint, "type: string\nsecret: true\ndefault: open", `config field "endpoint" of adapter "identity_client" in cell "identity_client" is marked secret and carries a default`},
		"a secret that is not required":       {clientFile, endpoint, "type: string\nsecret: true", `config field "endpoint" of adapter "identity_client" in cell "identity_client" is marked secret and is not required`},
		"a port of a cell and of the spec":    {clientFile, port + " trait", "ChatStore", "controllers.yaml declares the port ChatStore and the cell identity_client provides the same name, rename one of them"},
		"messages of a client in two modules": {clientFile, port + " messages 0 module", "types::role_messages", "one client has one module"},
		"a port of a client in the cell":      {clientFile, port + " module", "adapter::identity_client::port", "the module of a port starts with port::"},
		"a cell that needs an unknown port":   {clientFile, adapter + " ports", "- Moon", `adapter "identity_client" consumes port "Moon" and no cell provides an adapter for it`},
		"adapters that need each other":       {clientFile, adapter + " ports", "- TicketVerifier", "the adapters of IdentityClient, TicketVerifier consume each other in a cycle"},
		"a token that nobody provides":        {clientFile, adapter + " ports", "- TokenSource", `adapter "identity_client" consumes port "TokenSource" and no cell provides an adapter for it`},
	} {
		t.Run(name, func(t *testing.T) {
			root := copyOfTheProgram(t)

			if c.at == "" {
				if err := os.Remove(filepath.Join(root, c.file)); err != nil {
					t.Fatal(err)
				}
			} else {
				programtest.Set(t, root, c.file, c.at, c.to)
			}

			if _, err := generate(t, root, cellsOfTheProgram...); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("the error is %v, want %s", err, c.want)
			}
		})
	}
}
