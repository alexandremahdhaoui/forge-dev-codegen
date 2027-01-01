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

package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusal"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/pkg/cellmanifest"
)

const socialProgram = "../../internal/hexrust/testdata/social"

func inputOfTheProgram(t *testing.T) GenerateInput {
	t.Helper()

	wiring, err := os.ReadFile(filepath.Join(socialProgram, "wiring.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	return GenerateInput{
		Name: "social", Kind: "hexagonal", Language: "rust", SrcDir: socialProgram, WiringSpec: string(wiring),
		Layout: map[string]interface{}{"cells": []interface{}{"driver/lines", "driver/tray", "adapter/identity_client"}},
	}
}

func TestTheEngineAnswersTheRootOfAProgramAndNoCellManifest(t *testing.T) {
	out, err := NewHandlers().Generate(context.Background(), inputOfTheProgram(t))
	if err != nil {
		t.Fatalf("generating: %v", err)
	}

	byPath := map[string]string{}
	for _, f := range out.Files {
		byPath[f.Path] = f.Content
	}

	if !strings.Contains(byPath["src/driver/mod.rs"], "pub mod lines;") {
		t.Errorf("src/driver/mod.rs mounts no cell\n%s", byPath["src/driver/mod.rs"])
	}

	if _, given := byPath[cellmanifest.FileName]; given {
		t.Error("the root reads manifests and never writes one")
	}

	for _, file := range []string{"controllers.yaml", "src/driver/lines/zz_generated_cell.yaml"} {
		if !slices.Contains(out.Reads, file) {
			t.Errorf("a change in %s does not build the root again, the list holds %q", file, out.Reads)
		}
	}
}

func TestAnInputThatTheEngineCannotFillIsRefusedByName(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*GenerateInput)
		want   string
	}{
		"another kind":          {func(input *GenerateInput) { input.Kind = "cli" }, "cli"},
		"another language":      {func(input *GenerateInput) { input.Language = "go" }, "go"},
		"no wiring":             {func(input *GenerateInput) { input.WiringSpec = "" }, "names no wiring file"},
		"cells that is no list": {func(input *GenerateInput) { input.Layout["cells"] = "rest" }, "cells is a list of directories below src, such as driver/rest"},
		"a port in the layout":  {func(input *GenerateInput) { input.Layout["ports"] = []interface{}{} }, `unknown key "ports", the only key is cells`},
		"a helper in the layout": {
			func(input *GenerateInput) { input.Layout["helpers"] = []interface{}{"presence"} },
			`unknown key "helpers", the only key is cells`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			input := inputOfTheProgram(t)
			c.change(&input)

			if _, err := generate(input); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("the error is %v, want %s", err, c.want)
			}
		})
	}
}

func TestEachMistakeInTheDocumentsIsRefusedOnItsLineAndTheBuildSaysTheSame(t *testing.T) {
	const (
		cells = `
layout:
  cells:
    - driver/lines
    - driver/tray
    - adapter/identity_client
`
		keysOfTheWiring = "the keys are binary, drivers, envPrefix, injectErrors, main, ports and storage, injectErrors has the key default, an entry of storage has the key default, " +
			"an entry of ports has the keys adapters, default and keptEvents, an entry of adapters has the key adapterPolicy, adapterPolicy has the keys defaultOperation and maxConcurrentCalls, defaultOperation has the key timeLimit, " +
			"an entry of drivers has the keys enabled and limits, and limits has the keys openRequests and requestTimeLimit"
	)

	for name, test := range map[string]struct {
		wiring, config string
		want           []string
	}{
		"unknown keys": {"binary: social\nport: a\nports:\n  ChatStore:\n    default: chat_sqlite\n    adapter: a\n", cells, []string{
			`wiring:2: unknown key "port", the keys are binary, drivers, envPrefix, injectErrors, main, ports and storage, injectErrors has the key default, an entry of storage has the key default, an entry of ports has the keys adapters, default and keptEvents, an entry of adapters has the key adapterPolicy, adapterPolicy has the keys defaultOperation and maxConcurrentCalls, defaultOperation has the key timeLimit, an entry of drivers has the keys enabled and limits, and limits has the keys openRequests and requestTimeLimit`,
			`wiring:6: unknown key "adapter", the keys are binary, drivers, envPrefix, injectErrors, main, ports and storage, injectErrors has the key default, an entry of storage has the key default, an entry of ports has the keys adapters, default and keptEvents, an entry of adapters has the key adapterPolicy, adapterPolicy has the keys defaultOperation and maxConcurrentCalls, defaultOperation has the key timeLimit, an entry of drivers has the keys enabled and limits, and limits has the keys openRequests and requestTimeLimit`,
		}},
		"values of another type and an unknown key": {"binary: 5\ndrivers:\n  lines:\n    enabled: yess\n  spare: a\n  tray:\n    enable: true\nports:\n  - a\n", cells, []string{
			`wiring:7: unknown key "enable", the keys are binary, drivers, envPrefix, injectErrors, main, ports and storage, injectErrors has the key default, an entry of storage has the key default, an entry of ports has the keys adapters, default and keptEvents, an entry of adapters has the key adapterPolicy, adapterPolicy has the keys defaultOperation and maxConcurrentCalls, defaultOperation has the key timeLimit, an entry of drivers has the keys enabled and limits, and limits has the keys openRequests and requestTimeLimit`,
			`wiring:1: key "binary" holds a number, it takes a text, so put it in quotes`,
			`wiring:4: key "drivers.lines.enabled" holds a text, it takes true or false`,
			`wiring:5: key "drivers.spare" holds a text, it takes a map`,
			`wiring:8: key "ports" holds a list, it takes a map`,
		}},
		"a prefix without a value": {"binary: social\nenvPrefix:\n", cells, []string{
			`wiring:2: envPrefix is empty, remove the key and binary gives the prefix`,
		}},
		"a prefix in lower case": {"binary: social\nenvPrefix: golden\n", cells, []string{
			`wiring:2: envPrefix "golden" starts no name of a variable, use capital letters, digits and underscores, and no digit in front`,
		}},
		"a binary and a default": {"binary: \"\"\nports:\n  ChatStore: {}\n", cells, []string{
			`wiring:1: binary is empty, it names the binary main lands in`,
			`wiring:3: port "ChatStore" is empty, write default to choose one of several adapters, write adapters with the adapterPolicy of an adapter, or write keptEvents for the events of a store`,
		}},
		"events without a known size": {"binary: social\nports:\n  ChatEventSubscribe:\n    keptEvents: 8\n  Guests:\n    keptEvents: 8 MB\n  Openings:\n    keptEvents: 0MB\n", cells, []string{
			`wiring:4: key "ports.ChatEventSubscribe.keptEvents" holds a number, it takes a text, so put it in quotes`,
		}},
		"events with a wrong size": {"binary: social\nports:\n  Guests:\n    keptEvents: 8 MB\n  Openings:\n    keptEvents: 0MB\n", cells, []string{
			`wiring:4: port "Guests": keptEvents is "8 MB", write a number above 0 with one of the units kB, MB, GB, KiB, MiB and GiB, such as 8MB`,
			`wiring:6: port "Openings": keptEvents is "0MB", write a number above 0 with one of the units kB, MB, GB, KiB, MiB and GiB, such as 8MB`,
		}},
		"events of a port without a feed": {"binary: social\ndrivers:\n  lines:\n    enabled: true\n  spare:\n    enabled: true\nports:\n  ChatEventSubscribe:\n    default: chat_event_memory_feed\n    keptEvents: 8MB\n  IdentityClient:\n    adapters:\n      identity_client:\n        adapterPolicy:\n          defaultOperation:\n            timeLimit: 5s\n  TicketVerifier:\n    default: ticket_verifier_client\n    keptEvents: 8MB\nstorage:\n  friends:\n    default: sqlite\n", cells, []string{
			`wiring:9: wiring port "ChatEventSubscribe": chat_event_memory_feed is its only adapter, so default chooses nothing, remove default`,
			`wiring:19: port "TicketVerifier" keeps no events, so keptEvents limits nothing, remove keptEvents`,
		}},
		"policies without a use": {"binary: social\ndrivers:\n  lines:\n    enabled: true\n  spare:\n    enabled: true\nports:\n  IdentityClient:\n    adapters:\n      identity_client:\n        adapterPolicy:\n          defaultOperation:\n            timeLimit: 5s\n          maxConcurrentCalls: 5\n  TicketVerifier:\n    default: ticket_verifier_client\n    adapters:\n      ticket_verifier_client:\n        adapterPolicy:\n          maxConcurrentCalls: 5\n          defaultOperation:\n            timeLimit: 5s\n      ticket_verifier_jwks:\n        adapterPolicy:\n          maxConcurrentCalls: 5\n  ChatEventSubscribe:\n    keptEvents: 8MB\nstorage:\n  friends:\n    default: sqlite\n", cells, []string{
			`wiring:14: adapter "identity_client" of port "IdentityClient" takes no maxConcurrentCalls, remove maxConcurrentCalls`,
			`wiring:22: adapter "ticket_verifier_client" of port "TicketVerifier" waits for no answer, so timeLimit limits nothing, remove defaultOperation`,
			`wiring:20: adapter "ticket_verifier_client" of port "TicketVerifier" takes no maxConcurrentCalls, remove maxConcurrentCalls`,
			`wiring:23: port "TicketVerifier" has no adapter "ticket_verifier_jwks", the adapters are ticket_verifier_client, ticket_verifier_secret`,
		}},
		"policies without a limit": {"binary: social\nports:\n  Clock:\n    adapters:\n  IdentityClient:\n    adapters:\n      identity_client:\n  TicketVerifier:\n    adapters:\n      ticket_verifier_client:\n        adapterPolicy:\n", cells, []string{
			`wiring:4: port "Clock": adapters is empty, name an adapter with its adapterPolicy or remove adapters`,
			`wiring:7: adapter "identity_client" of port "IdentityClient" has no adapterPolicy, or its adapterPolicy is empty. Write defaultOperation or maxConcurrentCalls below ports.IdentityClient.adapters.identity_client.adapterPolicy, or remove the adapter`,
			`wiring:11: adapter "ticket_verifier_client" of port "TicketVerifier" has no adapterPolicy, or its adapterPolicy is empty. Write defaultOperation or maxConcurrentCalls below ports.TicketVerifier.adapters.ticket_verifier_client.adapterPolicy, or remove the adapter`,
		}},
		"a policy with a wrong name and a limit in the wrong place": {"binary: social\nports:\n  Guests:\n    adapters:\n      guests_threads:\n        adapterPolicie:\n          maxConcurrentCalls: 5\n  Openings:\n    adapters:\n      openings_threads:\n        maxConcurrentCalls: 5\n", cells, []string{
			`wiring:6: unknown key "adapterPolicie", ` + keysOfTheWiring,
			`wiring:11: unknown key "maxConcurrentCalls", ` + keysOfTheWiring,
		}},
		"a policy with a wrong number": {"binary: social\nports:\n  Guests:\n    adapters:\n      guests_threads:\n        adapterPolicy:\n          maxConcurrentCalls: 0\n", cells, []string{
			`wiring:7: adapter "guests_threads" of port "Guests": maxConcurrentCalls is 0, write a number from 1 to 4294967295 such as 50`,
		}},
		"a misspelled driver": {"binary: social\ndrivers:\n  lines:\n    enabled: true\n  web:\n    enabled: true\n", cells, []string{
			`wiring:5: wiring driver "web": no cell manifest provides a driver with that name, the cells provide lines, spare`,
		}},
		"a missing driver": {"binary: social\ndrivers:\n  lines:\n    enabled: true\n", cells, []string{
			`wiring:2: wiring the drivers: cell "lines" provides driver "spare" and the wiring never names it`,
		}},
		"two ports": {"binary: social\ndrivers:\n  lines:\n    enabled: true\n  spare:\n    enabled: true\nports:\n  Clock:\n    default: clock_system\n  TicketVerifier:\n    default: postgres\n  ChatEventSubscribe:\n    keptEvents: 8MB\nstorage:\n  friends:\n    default: postgres\n", cells, []string{
			`wiring:16: wiring the storage of friends: the default is "postgres", and its stores have the adapters memory, sqlite`,
			`wiring:8: wiring port "Clock": clock_system is its only adapter, so the entry chooses nothing, remove the entry`,
			`wiring:7: adapter "identity_client" of port "IdentityClient" waits for an answer and has no timeLimit. Add a line such as timeLimit: 5s below ports.IdentityClient.adapters.identity_client.adapterPolicy.defaultOperation`,
			`wiring:11: wiring port "TicketVerifier": the default is "postgres", which no cell provides, the cells provide ticket_verifier_client, ticket_verifier_secret`,
		}},
		"a store below ports": {"binary: social\ndrivers:\n  lines:\n    enabled: true\n  spare:\n    enabled: true\nports:\n  ChatStore:\n    default: chat_sqlite\n  IdentityClient:\n    adapters:\n      identity_client:\n        adapterPolicy:\n          defaultOperation:\n            timeLimit: 5s\n  TicketVerifier:\n    default: ticket_verifier_client\n  ChatEventSubscribe:\n    keptEvents: 8MB\nstorage:\n  friends:\n    default: sqlite\n  hotel:\n    default: sqlite\n", cells, []string{
			`wiring:23: wiring the storage: no store of controllers.yaml has the domain "hotel", the domains are friends`,
			`wiring:8: wiring port "ChatStore": it is a store, and one choice counts for all stores of a domain, so write default below storage.friends`,
		}},
		"clients without a time limit": {"binary: social\ndrivers:\n  lines:\n    enabled: true\n  spare:\n    enabled: true\nports:\n  TicketVerifier:\n    default: ticket_verifier_client\n    timeLimit: 5s\n  IdentityClient:\n    default: identity_client\n  ChatEventSubscribe:\n    keptEvents: 8MB\nstorage:\n  friends:\n    default: sqlite\n", cells, []string{
			`wiring:11: adapter "identity_client" of port "IdentityClient" waits for an answer and has no timeLimit. Add a line such as timeLimit: 5s below ports.IdentityClient.adapters.identity_client.adapterPolicy.defaultOperation`,
			`wiring:10: unknown key "timeLimit" below ports.TicketVerifier, remove timeLimit, because no adapter of the port has a timeLimit`,
		}},
		"a time limit in the old place": {"binary: social\ndrivers:\n  lines:\n    enabled: true\n  spare:\n    enabled: true\nports:\n  TicketVerifier:\n    default: ticket_verifier_client\n  IdentityClient:\n    timeLimit: 5s\n  ChatEventSubscribe:\n    keptEvents: 8MB\nstorage:\n  friends:\n    default: sqlite\n", cells, []string{
			`wiring:11: unknown key "timeLimit" below ports.IdentityClient, write timeLimit below ports.IdentityClient.adapters.identity_client.adapterPolicy.defaultOperation`,
		}},
		"a wiring without ports": {"binary: social\ndrivers:\n  lines:\n    enabled: true\n  spare:\n    enabled: true\n", cells, []string{
			`wiring:1: wiring the storage of friends: its stores have the adapters memory, sqlite and the wiring names no default, write default: sqlite below storage.friends`,
			`wiring:1: port "ChatEventSubscribe" keeps the last events for all its streams and has no keptEvents. Add a line such as keptEvents: 8MB below ports.ChatEventSubscribe`,
			`wiring:1: adapter "identity_client" of port "IdentityClient" waits for an answer and has no timeLimit. Add a line such as timeLimit: 5s below ports.IdentityClient.adapters.identity_client.adapterPolicy.defaultOperation`,
			`wiring:1: wiring the ports: controller "AuthenticationController" consumes port "TicketVerifier", the cells provide ticket_verifier_client, ticket_verifier_secret for it and the wiring names no choice`,
		}},
		"a time limit of zero": {"binary: social\nports:\n  IdentityClient:\n    adapters:\n      identity_client:\n        adapterPolicy:\n          defaultOperation:\n            timeLimit: 0s\n", cells, []string{
			`wiring:8: adapter "identity_client" of port "IdentityClient": timeLimit is "0s", write a time of at least 1ms such as 5s or 500ms`,
		}},
		"limits without a limit": {"binary: social\ndrivers:\n  lines:\n    enabled: true\n    limits: {}\n  spare:\n    enabled: true\n    limits:\n  tray:\n    enabled: true\n    limits:\n      openRequests:\n", cells, []string{
			`wiring:5: driver "lines": limits is empty. Write openRequests and requestTimeLimit for a driver that answers HTTP or gRPC requests, or remove limits`,
			`wiring:8: driver "spare": limits is empty. Write openRequests and requestTimeLimit for a driver that answers HTTP or gRPC requests, or remove limits`,
			`wiring:11: driver "tray": limits is empty. Write openRequests and requestTimeLimit for a driver that answers HTTP or gRPC requests, or remove limits`,
		}},
		"the cells": {"binary: social\n", "layout:\n  cells:\n    - driver/lines\n    - controller/a\n    - driver/lines\n    - driver/web\n", []string{
			`config:4: mounting cell "controller/a": a cell is a directory of src/driver or src/adapter, such as driver/rest or adapter/identity_client`,
			`config:5: mounting cell "driver/lines": it is listed twice`,
			`config:6: mounting cell "driver/web": src/driver/web/forge-dev.yaml is missing, a listed cell owns its own generator`,
		}},
		"the layout": {"binary: social\n", "layout:\n  cells:\n    - 1\n  ports: a\n", []string{
			`config:4: reading layout: unknown key "ports", the only key is cells`,
			`config:3: reading cells entry 0: it is a directory below src, such as driver/rest, not 1`,
		}},
	} {
		t.Run(name, func(t *testing.T) {
			input := inputOfTheProgram(t)
			input.WiringSpec, input.Layout = test.wiring, nil

			if err := yaml.Unmarshal([]byte(test.config), &input); err != nil {
				t.Fatalf("reading the config: %v", err)
			}

			_, build := generate(input)

			answer, err := NewHandlers().Generate(context.Background(), input)
			if err != nil {
				t.Fatalf("the check answers no refusal: %v", err)
			}

			documents := map[string]string{refusal.Wiring: test.wiring, refusal.Config: test.config}
			refusaltest.CheckAgainstTheBuild(t, documents, build, answer.Refusals, test.want...)
		})
	}
}

func TestAMistakeInTheSchemaOfAPortStandsOnItsLineOfTheOpenAPIDocument(t *testing.T) {
	root := programtest.CopyFiles(t, "../../demo/lsp-rust", "Cargo.toml", "controllers.yaml", "wiring.yaml", "forge-dev.yaml", "api/menu.v1.yaml",
		"src/driver/cli/forge-dev.yaml", "src/driver/cli/zz_generated_cell.yaml", "src/driver/lsp/forge-dev.yaml", "src/driver/lsp/zz_generated_cell.yaml")

	for name, test := range map[string]struct {
		document string
		want     []string
	}{
		"a format in an object below a map": {
			"openapi: 3.0.3\ncomponents:\n  schemas:\n    Menu:\n      type: object\n      properties:\n        dishes:\n          type: object\n          additionalProperties:\n            $ref: \"#/components/schemas/Dish\"\n    Dish:\n      type: object\n      properties:\n        minutes:\n          type: integer\n          format: int64\n",
			[]string{`openapi:16: unknown key "format", the keys are $ref, additionalProperties, allOf, description, discriminator, enum, exclusiveMaximum, exclusiveMinimum, items, maxItems, maxLength, maximum, minItems, minLength, minimum, nullable, oneOf, pattern, properties, required, type, x-defines, x-refers`},
		},
		"an object in place": {
			"openapi: 3.0.3\ncomponents:\n  schemas:\n    Menu:\n      type: object\n      properties:\n        dishes:\n          type: array\n          items:\n            type: object\n            properties:\n              name:\n                type: string\n",
			[]string{`openapi:9: items: it describes an object in place, write the object as a schema below components.schemas and name the schema with $ref`},
		},
		"a word without a check in a schema that no port reaches": {
			"openapi: 3.0.3\ncomponents:\n  schemas:\n    Menu:\n      type: object\n      properties:\n        name:\n          type: string\n    Week:\n      uniqueItems: true\n",
			[]string{`openapi:9: the document that openapi.specPath names: line 10, column 7: unsupported keyword "uniqueItems"`},
		},
	} {
		t.Run(name, func(t *testing.T) {
			programtest.Write(t, root, "api/menu.v1.yaml", test.document)

			input := GenerateInput{
				Name: "menu", Kind: "hexagonal", SrcDir: root, WiringSpec: programtest.Read(t, root, "wiring.yaml"), OpenapiSpec: test.document,
				Layout: map[string]interface{}{"cells": []interface{}{"driver/cli", "driver/lsp"}},
			}
			_, build := generate(input)

			answer, err := NewHandlers().Generate(context.Background(), input)
			if err != nil {
				t.Fatalf("the check answers no refusal: %v", err)
			}

			refusaltest.CheckAgainstTheBuild(t, map[string]string{refusal.OpenAPI: test.document}, build, answer.Refusals, test.want...)
		})
	}
}

func TestAMistakeOfAParameterNeverPointsIntoTheWiring(t *testing.T) {
	const source = "../../demo/memo"

	root := programtest.CopyFiles(t, source, "Cargo.toml", "controllers.yaml", "wiring.yaml",
		"src/driver/cli/forge-dev.yaml", "src/driver/cli/zz_generated_cell.yaml", "src/driver/rest/forge-dev.yaml", "src/driver/rest/zz_generated_cell.yaml")
	programtest.Change(t, root, "src/driver/cli/zz_generated_cell.yaml", "type: array", "type: list")

	out, err := NewHandlers().Generate(context.Background(), GenerateInput{
		Name: "memo", Kind: "hexagonal", SrcDir: root, WiringSpec: programtest.Read(t, root, "wiring.yaml"),
		Layout: map[string]interface{}{"cells": []interface{}{"driver/cli", "driver/rest"}},
	})
	if err == nil || !strings.Contains(err.Error(), `mapping key "tags"`) {
		t.Fatalf("wanted an error without a place, got %+v and %v", out, err)
	}
}
