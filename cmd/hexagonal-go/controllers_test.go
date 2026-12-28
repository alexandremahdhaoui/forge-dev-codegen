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

package main

import (
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/goprogramtest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/refusaltest"
)

func TestAMistakeInTheControllersStandsAtItsLineOfThatFile(t *testing.T) {
	const (
		commands   = "driver/clidriver"
		reconciler = "controller/reconcilercontroller"
	)

	for name, test := range map[string]struct{ program, cell, old, new, want string }{
		"a login through a missing client": {
			"desk", commands, "controllers:\n  Mail:\n    ports:\n",
			"login:\n  adapters:\n    - client\n  spec:\n    client:\n      port: IdentityClient\n      rpc: VerifyTicket\n      request:\n        token: token\n      reply:\n        id: account_id\ncontrollers:\n  Door:\n    methods:\n      open:\n        subject: true\n  Mail:\n    ports:\n",
			`controllers.yaml:82: login: declaring the client adapter of TicketVerifier: port "IdentityClient" is provided by no cell, the cells provide none`,
		},
		"a port without a kind": {
			"desk", commands, "controllers:\n  Mail:\n    ports:\n", "controllers:\n  Mail:\n    ports:\n      - PostOffice\n",
			`controllers.yaml:80: controller "Mail": port PostOffice is not declared, give the entry a kind, or add the cell of a client such as adapter/placesclientadapter`,
		},
		"a type that no reconciler uses": {
			"website", reconciler, "reconcilers:\n", "types:\n  Reading:\n    place: string\nreconcilers:\n",
			`controllers.yaml:15: types: a reconciler declares no port yet, so nothing in a program with reconcilers uses this block, remove it`,
		},
		"reconcilers beside commands": {
			"website", commands, "", "",
			`controllers.yaml:15: reconcilers: a program has either commands or reconcilers, and layout.cells names driver/clidriver`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := goprogramtest.Copy(t, "../../demo/"+test.program)
			if test.program == "desk" {
				goprogramtest.Build(t, root)
			}

			if test.old != "" {
				goprogramtest.Change(t, root, "controllers.yaml", test.old, test.new)
			}

			refusaltest.CheckInput(t, GenerateInput{
				Name: test.program, Kind: "hexagonal", Language: "go", Version: "0.1.0", SrcDir: root,
				WiringSpec: goprogramtest.Read(t, root, "wiring.yaml"), Layout: map[string]any{"cells": []any{test.cell}},
			}, map[string]string{"controllers.yaml": goprogramtest.Read(t, root, "controllers.yaml")},
				generate, NewHandlers().Generate, func(o *GenerateOutput) []Refusal { return o.Refusals }, test.want)
		})
	}
}
