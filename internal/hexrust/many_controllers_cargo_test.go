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

package hexrust_test

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

func forEachAnimal(text string) string {
	all := strings.Builder{}
	for _, animal := range []string{"Ant", "Bear", "Crow", "Dove", "Eel", "Fox", "Goat", "Hare"} {
		all.WriteString(strings.NewReplacer("Animal", animal, "animal", strings.ToLower(animal)).Replace(text))
	}

	return all.String()
}

func TestTheNumberOfControllersStoresAndPortsHasNoEffectOnLint(t *testing.T) {
	t.Parallel()

	root := programtest.Copy(t, "testdata/crowd")

	const methods = "    methods:\n      find:\n        input: Thing\n        answer: Thing\n"

	programtest.Write(t, root, "controllers.yaml", "settings:\n"+forEachAnimal("  animalFood:\n    type: string\n    default: hay\n    description: Food of the animal\n")+
		"types:\n  Thing:\n    id: string\n"+forEachAnimal("  Animal:\n    id: string\n")+
		"stores:\n"+forEachAnimal("  AnimalStore:\n    storage: crowd\n    row: Animal\n    key: id\n    lookups: []\n    adapters:\n      - memory\n      - sqlite\n")+
		"controllers:\n"+forEachAnimal("  Animal:\n    ports:\n      - CrowdClient\n"+forEachAnimal("      - AnimalStore\n")+methods)+
		"  Zoo:\n    ports:\n"+forEachAnimal("      - kind: callInParallel\n        name: AnimalCalls\n        adapters:\n          - threads\n        spec:\n          calls: Animal.find\n")+
		forEachAnimal("      - kind: readConfig\n        name: AnimalFood\n        adapters:\n          - setting\n        spec:\n          setting: animalFood\n")+methods)

	change(t, root, "wiring.yaml", "ports:\n", "ports:\n"+forEachAnimal("  AnimalCalls:\n    adapters:\n      animal_calls_threads:\n        adapterPolicy:\n          maxConcurrentCalls: 8\n"))

	programtest.Write(t, root, "api/crowd.v1.yaml", "openapi: 3.1.0\ninfo:\n  title: Crowd\n  version: 1.0.0\npaths:\n"+
		forEachAnimal("  /animals:\n    post:\n      operationId: findAnimal\n      requestBody:\n        required: true\n        content:\n          application/json:\n            schema:\n              $ref: \"#/components/schemas/Item\"\n      responses:\n        \"200\":\n          description: The item\n          content:\n            application/json:\n              schema:\n                $ref: \"#/components/schemas/Item\"\n")+
		"components:\n  schemas:\n    Item:\n      type: object\n      required:\n        - id\n      properties:\n        id:\n          type: string\n")
	programtest.Write(t, root, "api/crowd.v1.proto", "syntax = \"proto3\";\n\npackage sample.crowd.v1;\n\nservice Crowd {\n"+
		forEachAnimal("  rpc FindAnimal(Item) returns (Item);\n")+"}\n\nmessage Item {\n  string id = 1;\n}\n")

	const calls = "layout:\n  calls:\n"
	programtest.Write(t, root, "src/driver/rest/forge-dev.yaml", "name: crowd\nkind: rest\nopenapi:\n  specPath: ../../../api/crowd.v1.yaml\n"+calls+strings.Replace(forEachAnimal("    findAnimal:\n      method: Animal.find\n"), "Ant.find", "Zoo.find", 1))

	for _, kind := range []string{"grpc", "udp"} {
		programtest.Write(t, root, "src/driver/"+kind+"/forge-dev.yaml", "name: crowd\nkind: "+kind+"\nproto:\n  specPath: ../../../api/crowd.v1.proto\n"+calls+forEachAnimal("    FindAnimal:\n      method: Animal.find\n"))
	}

	for _, animal := range strings.Fields(forEachAnimal("Animal ") + "Zoo") {
		programtest.Write(t, root, "src/controller/"+strings.ToLower(animal)+"_controller.rs", strings.ReplaceAll(`use crate::controller::{AnimalControllerImpl, AnimalMethods, AnimalPorts, ControllerError};
use crate::types::thing::Thing;

impl AnimalMethods for AnimalControllerImpl {
    fn find(&self, _: &AnimalPorts, input: Thing) -> Result<Thing, ControllerError> {
        Ok(input)
    }
}
`, "Animal", animal))
	}

	programtest.Build(t, root)

	if out, err := cargo(t, root, "clippy", "--all-targets", "--", "-D", "warnings"); err != nil {
		t.Fatalf("cargo clippy: %v\n%s", err, out)
	}
}
