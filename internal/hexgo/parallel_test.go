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

package hexgo_test

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/yamltest"
)

type generation func(t *testing.T, root string) (map[string]string, error)

func generateInOrder(t *testing.T, root string, steps ...generation) error {
	t.Helper()

	for _, step := range steps {
		files, err := step(t, root)
		if err != nil {
			return err
		}

		for file, content := range files {
			goprogramtest.Write(t, root, file, content)
		}
	}

	return nil
}

func generateTheInn(t *testing.T, documents map[string]string) (inGo, inRust error) {
	t.Helper()

	goRoot, rustRoot := goprogramtest.Copy(t, inn+"/go"), programtest.Copy(t, inn+"/rust")

	for _, root := range []string{goRoot, rustRoot} {
		goprogramtest.Write(t, root, "api/bell.v1.yaml", goprogramtest.Read(t, inn, "api/bell.v1.yaml"))

		for file, content := range documents {
			goprogramtest.Write(t, root, file, content)
		}
	}

	goprogramtest.Write(t, goRoot, "internal/driver/clidriver/cli.yaml", documents["cli.yaml"])
	goprogramtest.Write(t, rustRoot, "src/driver/cli/cli.yaml", documents["cli.yaml"])

	rest := func(name string) generation {
		return func(t *testing.T, root string) (map[string]string, error) {
			t.Helper()

			return goprogramtest.GenerateServer(t, root, "internal/"+name)
		}
	}
	inGo = generateInOrder(t, goRoot, goprogramtest.GenerateCommands, rest("adapter/bellclientadapter"), rest("driver/restdriver"), goprogramtest.GenerateRoot)

	cell := func(name string) generation {
		return func(t *testing.T, root string) (map[string]string, error) {
			t.Helper()

			return programtest.GenerateCell(t, root, name)
		}
	}
	inRust = generateInOrder(t, rustRoot, cell("adapter/bell_client"), cell("driver/cli"), cell("driver/rest"), programtest.GenerateRoot)

	return inGo, inRust
}

func TestAWrongPortThatCallsInParallelIsRefusedInBothLanguagesWithTheSameWords(t *testing.T) {
	const (
		declared = "controllers.yaml"
		wiring   = "wiring.yaml"
		guests   = "controllers/Reception/ports/0"
		threads  = "ports/Guests/adapters/guests_threads"
		limit    = threads + "/adapterPolicy/maxConcurrentCalls"
		opening  = "kind: callInParallel\nname: MoreOpenings\nadapters:\n  - threads\nspec:\n  calls: Keeper.open"
	)

	for name, test := range map[string]struct{ file, at, to, want string }{
		"another adapter":          {declared, guests + "/adapters/0", "processes", `callInParallel port "Guests": adapters is a list with the one name threads`},
		"no adapter":               {declared, guests + "/adapters", "", `callInParallel port "Guests": adapters is a list with the one name threads`},
		"no spec":                  {declared, guests + "/spec", "", `callInParallel port "Guests": spec: it holds null, it takes a map with the keys calls`},
		"another key":              {declared, guests + "/spec/limit", "5", `callInParallel port "Guests": spec: unknown key "limit", the keys are calls`},
		"a call without a method":  {declared, guests + "/spec/calls", "Guest", `callInParallel port "Guests": calls: "Guest" names no method, write Controller.method`},
		"an unknown controller":    {declared, guests + "/spec/calls", "Visitor.visit", `calls: controllers.yaml has no controller Visitor, the controllers are Bell, Guest, Keeper, Reception, Tower`},
		"an unknown method":        {declared, guests + "/spec/calls", "Guest.leave", `calls: controller Guest has no method leave, the methods are meet, visit`},
		"a method without input":   {declared, "controllers/Keeper/methods/open", "{}", `callInParallel port "Openings": calls: Keeper.open has no input, and each entry of the list is the input of one call`},
		"a method with a ticket":   {declared, "controllers/Keeper/methods/open", "input: Room\nsubject: true", `callInParallel port "Openings": calls: Keeper.open carries subject: true, and only a driver checks a ticket`},
		"a method with a stream":   {declared, "controllers/Keeper/methods/open", "input: Room\nstream: Room", `callInParallel port "Openings": calls: Keeper.open gives a stream, and each call gives one answer`},
		"a circle of two":          {declared, "controllers/Guest/ports/0", "kind: callInParallel\nname: Receptions\nadapters:\n  - threads\nspec:\n  calls: Reception.gather", `controller "Guest": the ports of the kind callInParallel call each other in a circle: Guest, Reception, Guest`},
		"a circle of one":          {declared, guests + "/spec/calls", "Reception.gather", `controller "Reception": the ports of the kind callInParallel call each other in a circle: Reception, Reception`},
		"a store of the caller":    {declared, "controllers/Reception/ports/3", "RoomStore", `controller "Reception": it lists the store RoomStore and a port of the kind callInParallel`},
		"a store in the middle":    {declared, "controllers/Guest/ports/3", opening, `controller "Guest": it lists the store RoomStore and a port of the kind callInParallel`},
		"no limit":                 {wiring, "ports/Guests", "", `adapter "guests_threads" of port "Guests" calls in parallel and has no maxConcurrentCalls. Add a line such as maxConcurrentCalls: 50 below ports.Guests.adapters.guests_threads.adapterPolicy`},
		"no adapters":              {wiring, "ports/Guests/adapters", "{}", `port "Guests": adapters is empty, name an adapter with its adapterPolicy or remove adapters`},
		"an adapter without value": {wiring, threads, "null", `adapter "guests_threads" of port "Guests" has no adapterPolicy, or its adapterPolicy is empty. Write defaultOperation or maxConcurrentCalls below ports.Guests.adapters.guests_threads.adapterPolicy, or remove the adapter`},
		"a policy without a value": {wiring, threads + "/adapterPolicy", "{}", `adapter "guests_threads" of port "Guests" has no adapterPolicy, or its adapterPolicy is empty`},
		"an unknown adapter":       {wiring, threads, "=> guest_threads", `port "Guests" has no adapter "guest_threads", the adapters are guests_threads`},
		"the refused old name":     {wiring, threads + "/adapterPolicy", "=> callPolicy", `unknown key "callPolicy", the keys are binary`},
		"a time in the policy":     {wiring, threads + "/adapterPolicy/defaultOperation", "timeLimit: 5s", `adapter "guests_threads" of port "Guests" calls in parallel, and nothing can stop a call that already runs, so remove defaultOperation. The clients of the called method have their own timeLimit`},
		"a limit without a value":  {wiring, limit, "null", `adapter "guests_threads" of port "Guests": maxConcurrentCalls has no value, write a value or remove the key`},
		"a limit below the port":   {wiring, "ports/Guests/maxConcurrentCalls", "5", `unknown key "maxConcurrentCalls", the keys are binary`},
		"a limit of zero":          {wiring, limit, "0", `adapter "guests_threads" of port "Guests": maxConcurrentCalls is 0, write a number from 1 to 4294967295 such as 50`},
		"a limit below zero":       {wiring, limit, "-1", `adapter "guests_threads" of port "Guests": maxConcurrentCalls is -1, write a number from 1 to 4294967295`},
		"a limit above all limits": {wiring, limit, "4294967296", `adapter "guests_threads" of port "Guests": maxConcurrentCalls is 4294967296`},
		"a limit as a text":        {wiring, limit, `"50"`, `key "ports.Guests.adapters.guests_threads.adapterPolicy.maxConcurrentCalls" holds a text, it takes a whole number`},
		"a limit of another port":  {wiring, "ports/Door", "adapters:\n  door_system:\n    adapterPolicy:\n      maxConcurrentCalls: 5", `adapter "door_system" of port "Door" takes no maxConcurrentCalls, remove maxConcurrentCalls`},
		"a time of another port":   {wiring, "ports/Door", "adapters:\n  door_system:\n    adapterPolicy:\n      defaultOperation:\n        timeLimit: 5s", `adapter "door_system" of port "Door" waits for no answer, so timeLimit limits nothing, remove defaultOperation`},
		"a time below the port":    {wiring, "ports/Guests/timeLimit", "5s", `unknown key "timeLimit" below ports.Guests, remove timeLimit, because no adapter of the port has a timeLimit`},
		"a needless default":       {wiring, "ports/Guests/default", "guests_threads", `wiring port "Guests": guests_threads is its only adapter, so default chooses nothing, remove default`},
	} {
		t.Run(name, func(t *testing.T) {
			documents := map[string]string{}
			for _, file := range []string{"api/inn.v1.yaml", "cli.yaml", declared, wiring} {
				documents[file] = goprogramtest.Read(t, inn, file)
			}

			documents[test.file] = yamltest.Change(t, documents[test.file], test.at, test.to)

			inGo, inRust := generateTheInn(t, documents)
			for language, err := range map[string]error{"Go": inGo, "Rust": inRust} {
				if err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "\n") {
					t.Errorf("%s refuses with\n%v\nwant one line with\n%s", language, err, test.want)
				}
			}
		})
	}
}

func TestAListOfChangesIsRefusedInTheCallerAndInTheCalledMethod(t *testing.T) {
	const writes = "kind: writeFile\nspec:\n  directory: innDir"

	for want, changes := range map[string][]struct{ at, to string }{
		`controller "Reception": its method print carries changes: true and it lists a port of the kind callInParallel`: {
			{"controllers/Reception/ports/3", writes},
			{"controllers/Reception/methods/print", "changes: true"},
		},
		`callInParallel port "Openings": calls: Keeper.open carries changes: true, and only a command can show the changes and ask`: {
			{"controllers/Keeper/ports/2", writes},
			{"controllers/Keeper/methods/open/changes", "true"},
		},
		`callInParallel port "Openings": calls: Keeper.open carries failAfter: true, and only a command gives an answer together with a failure`: {
			{"controllers/Keeper/methods/open/failAfter", "true"},
		},
	} {
		documents := map[string]string{}
		for _, file := range []string{"api/inn.v1.yaml", "cli.yaml", "controllers.yaml", "wiring.yaml"} {
			documents[file] = goprogramtest.Read(t, inn, file)
		}

		for _, change := range changes {
			documents["controllers.yaml"] = yamltest.Change(t, documents["controllers.yaml"], change.at, change.to)
		}

		inGo, inRust := generateTheInn(t, documents)
		for language, err := range map[string]error{"Go": inGo, "Rust": inRust} {
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s refuses with\n%v\nwant\n%s", language, err, want)
			}
		}
	}
}
