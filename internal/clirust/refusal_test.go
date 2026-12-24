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

package clirust_test

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clirust"
)

const readOnlyTool = `
parameters:
  homeDir: { type: string, format: directory, x-env: HOME, description: Home directory }
  name: { type: string, default: world, description: Name to greet }
commands:
  greet:
    description: Print a greeting
    parameters: [name, homeDir]
`

func enumNamed(name string) string {
	return strings.NewReplacer("  name:", "  "+name+":", "[name", "["+name, "default: world", "enum: [a], default: a").Replace(readOnlyTool)
}

func TestADeclarationThatGeneratesNothingIsRefusedByName(t *testing.T) {
	t.Parallel()

	const (
		documentKeys  = "the keys are commands, errors, parameters"
		commandKeys   = "the keys are arguments, description, parameters, ports, preview"
		parameterKeys = "the keys are additionalProperties, default, description, enum, format, items, minLength, type, x-env, x-secret"
	)

	for name, test := range map[string]struct{ old, new, want string }{
		"an unknown key of the document":           {"parameters:\n  homeDir", "version: 1\nparameters:\n  homeDir", `unknown key "version", ` + documentKeys},
		"an unknown key of a command":              {"description: Print a greeting", "description: Print a greeting\n    alias: hi", `command "greet": unknown key "alias", ` + commandKeys},
		"an unknown key of a parameter":            {"default: world", "default: world, x-flag: who", `parameter "name": unknown key "x-flag", ` + parameterKeys},
		"a key without a value":                    {"description: Print a greeting", "description:", `command "greet": key "description" has no value`},
		"a key that appears twice":                 {"commands:\n", "commands: {}\ncommands:\n", `key "commands" already set`},
		"no command":                               {"commands:\n  greet:\n    description: Print a greeting\n    parameters: [name, homeDir]\n", "commands: {}\n", "commands is empty, a tool has at least one command"},
		"an unknown parameter name":                {"[name, homeDir]", "[name, homeDir, nam]", `command "greet": it lists the parameter "nam", the parameters are configFile, homeDir, name`},
		"a parameter listed twice":                 {"[name, homeDir]", "[name, homeDir, name]", `command "greet": it lists the parameter "name" twice`},
		"a parameter without a description":        {", description: Name to greet", "", `parameter "name": it has no description, --help prints the description`},
		"a command without a description":          {"    description: Print a greeting\n", "", `command "greet": it has no description, --help prints the description`},
		"the parameter that the generator adds":    {"name: { type: string", "stateDir: { type: string, description: a }\n  name: { type: string", `parameter "stateDir": the name is reserved, the generator adds it to every tool that changes something`},
		"the parameter that skips the question":    {"name: { type: string", "force: { type: boolean, description: a }\n  name: { type: string", `parameter "force": the name is reserved, the generator adds the flag --force to every command that changes something`},
		"the command of the servers":               {"  greet:", "  serve:", `command "serve": the name is reserved, hexagonal-rust adds it to every tool with a server`},
		"a parameter name that is not camel case":  {"  name: {", "  a-name: {", `parameter "a-name": the name is not camel case`},
		"a command name that is not kebab case":    {"  greet:", "  Greet:", `command "Greet": the name is not kebab case`},
		"a secret with a default":                  {"default: world", "default: world, x-secret: true", `parameter "name": it carries x-secret and a default, git holds no secret`},
		"a directory that is no text":              {"type: string, format: directory", "type: integer, format: directory", `parameter "homeDir": format directory needs type: string and no enum`},
		"an unknown format":                        {"format: directory", "format: folder", `format "folder" generates nothing`},
		"a default that names no parameter":        {"default: world", `default: "{nam}"`, `mapping key "name": default "{nam}" names "nam"`},
		"a preview that also lists parameters":     {"parameters: [name, homeDir]", "parameters: [name, homeDir]\n    preview: write", `command "greet": it carries preview, so the parameters, the arguments and the ports come from the command "write"`},
		"a preview of a command that only prints":  {"  greet:", "  show: { description: a, preview: greet }\n  greet:", `command "show": preview names "greet", which is no command that changes something`},
		"a preview of an unknown command":          {"  greet:", "  show: { description: a, preview: gret }\n  greet:", `command "show": preview names "gret", which is no command that changes something`},
		"a port without a kind":                    {"[name, homeDir]", "[name, homeDir]\n    ports: [{ spec: { directory: homeDir } }]", `command "greet": port 0: the kind is "", the kinds of a command are`},
		"an unknown key of a port":                 {"[name, homeDir]", "[name, homeDir]\n    ports: [{ kind: readFile, directory: homeDir }]", `command "greet": port 0: unknown key "directory", the keys are kind, spec`},
		"a setting that names no parameter":        {"[name, homeDir]", "[name, homeDir]\n    ports: [{ kind: readFile, spec: { directory: dataDir } }]", `command "greet": port 0: readFile names "dataDir" as its directory, which is no parameter of the tool, the parameters are`},
		"a home directory from another variable":   {"x-env: HOME, ", "", `parameter "homeDir": it needs x-env: HOME, the usual path of the config file starts with the home directory`},
		"a home directory without a flag":          {"parameters: [name, homeDir]", "arguments: [homeDir, name]", `command "greet": arguments lists "homeDir", and the path of the config file needs --home-dir as a flag of the whole tool`},
		"another key in the line configFile":       {"  name: {", "  configFile: { type: string, default: a }\n  name: {", `parameter "configFile": unknown key "type", the keys are default`},
		"a line configFile without a path":         {"  name: {", "  configFile: {}\n  name: {", `parameter "configFile": it names no default, remove the line to keep the usual path`},
		"a second config file":                     {"  name: {", "  file: { type: string, format: config-file, description: a }\n  name: {", `parameter "file": format "config-file" generates nothing, the formats are directory, duration, program`},
		"a port of another cell with a wrong name": {"[name, homeDir]", "[name, homeDir]\n    ports: [greeting-store]", `command "greet": port 0: "greeting-store" is not the name of a port of another cell, such as GreetingStore`},
		"a port of another cell listed twice":      {"[name, homeDir]", "[name, homeDir]\n    ports: [GreetingStore, GreetingStore]", `command "greet": port 1: "GreetingStore" is listed twice`},
		"an empty list of ports":                   {"[name, homeDir]", "[name, homeDir]\n    ports: []", `command "greet": ports lists no value`},
		"an empty list of parameters":              {"  greet:", "  ping: { description: a, parameters: [] }\n  greet:", `command "ping": parameters lists no value`},
		"a secret that is no secret":               {"default: world", "default: world, x-secret: false", `parameter "name": key "x-secret" is false, a missing key means the same, so remove it`},
		"a description of only spaces":             {"description: Name to greet", `description: "  "`, `parameter "name": key "description" has no value`},
		"a boolean as a description":               {"description: Print a greeting", "description: true", `command "greet": key "description" holds a boolean, it takes a text, so put it in quotes`},
		"a format of another generator":            {"default: world", "default: world, format: date", `parameter "name": format "date" generates nothing, the formats are directory, duration, program`},
		"an enum value that Rust cannot name":      {"default: world", "default: a, enum: [a, 1st]", `key "name": enum value "1st" gives no Rust variant name`},
		"a parameter that Rust cannot name":        {"  name: {", "  self: { type: string, description: a }\n  name: {", `key "self": the name gives no field of a Rust struct`},
		"an enum with the name of a Rust type":     {readOnlyTool, enumNamed("string"), `parameter "string": its enum would have the name String, which the generated file already uses`},
		"an enum with the name of a command input": {readOnlyTool, enumNamed("greetInput"), `parameter "greetInput": its enum would have the name GreetInput, which the generated file already uses`},
		"a secret that may be too short":           {"default: world", "minLength: 7, x-secret: true", `mapping key "name": minLength 7 is too short, a config secret has at least 8 characters`},
		"a shortest length of an ordinary text":    {"default: world", "minLength: 9", `parameter "name": minLength needs x-secret: true, the key demands a longer secret`},
		"a secret directory":                       {"x-env: HOME, ", "x-env: HOME, x-secret: true, ", `parameter "homeDir": x-secret needs type: string without enum and without format`},
		"a secret duration":                        {"default: world", "format: duration, x-secret: true", `parameter "name": x-secret needs type: string without enum and without format`},
		"a secret choice among listed values":      {"default: world", "enum: [a, b], x-secret: true", `parameter "name": x-secret needs type: string without enum and without format`},
		"a secret boolean":                         {"type: string, default: world", "type: boolean, x-secret: true", `parameter "name": x-secret needs type: string without enum and without format`},
		"a secret list":                            {"type: string, default: world", "type: array, items: { type: string }, x-secret: true", `parameter "name": x-secret needs type: string without enum and without format`},
		"a variable that no shell can set":         {"default: world", `default: world, x-env: 'A B="c'`, `x-env "A B=\"c" is no name of an environment variable`},
		"an error that is not camel case":          {"commands:", "errors: { no-name: a }\ncommands:", `error "no-name": the name is not camel case`},
		"an error with two parts of a chain":       {"commands:", "errors: { noName: \"greeting: no name\" }\ncommands:", `error "noName": the message holds ": ", which separates the parts of an error chain`},
		"two errors with one message":              {"commands:", "errors: { noFile: the file is broken, noName: the file is broken }\ncommands:", `error "noName": the message "the file is broken" and the message "the file is broken" of the error "noFile" can print the same text, so no case can tell them apart`},
		"a message that another one can print":     {"commands:", "errors: { noFile: \"the {thing} is {state}\", noName: the file is broken }\ncommands:", `the message "the {thing} is {state}" of the error "noFile" can print the same text`},
		"two messages with crossed values":         {"commands:", "errors: { noFile: \"{thing} is broken\", noName: \"the file {name}\" }\ncommands:", `the message "{thing} is broken" of the error "noFile" can print the same text`},
		"a second document":                        {"commands:", "---\ncommands:", "the file holds a second document after ---, one file is one document"},
		"an error that Rust cannot name":           {"commands:", "errors: { self: a }\ncommands:", `error "self": the name gives no function of Rust`},
		"two errors with one name in Rust":         {"commands:", "errors: { noURL: a, noUrl: b }\ncommands:", `error "noUrl": the error "noURL" already has the name no_url in Rust`},
		"an error without a message":               {"commands:", "errors: { noName: }\ncommands:", `key "errors.noName" has no value`},
		"an error with a message that is no text":  {"commands:", "errors: { noName: [a] }\ncommands:", `error "noName": the message is no text`},
		"an error with two lines":                  {"commands:", "errors: { noName: \"a\\nb\" }\ncommands:", `error "noName": the message holds a line break or another control character`},
		"an error that only repeats a value":       {"commands:", "errors: { noName: \"{name}\" }\ncommands:", `error "noName": the message "{name}" holds no word of its own`},
		"an error with an open brace":              {"commands:", "errors: { noName: \"the name {name\" }\ncommands:", `error "noName": the message holds a brace that surrounds no name, a value is written as {title}`},
		"an error with a value that is no name":    {"commands:", "errors: { noName: \"the name {a-b}\" }\ncommands:", `error "noName": the message holds a brace that surrounds no name, a value is written as {title}`},
		"a list of errors without an entry":        {"commands:", "errors: {}\ncommands:", `errors is empty, leave the key out when no command refuses anything`},
		"a number as a setting of a port":          {"[name, homeDir]", "[name, homeDir]\n    ports: [{ kind: readFile, spec: { directory: 5 } }]", `command "greet": port 0: key "spec.directory" holds a number, it takes a text, so put it in quotes`},
		"a setting of a port without a value":      {"[name, homeDir]", "[name, homeDir]\n    ports: [{ kind: readFile, spec: { directory: } }]", `command "greet": port 0: key "spec.directory" has no value`},
		"a number in the list of parameters":       {"[name, homeDir]", "[name, 5]", `command "greet": key "parameters[1]" holds a number, it takes a text, so put it in quotes`},
		"a parameter without a declaration":        {"  name: {", "  other:\n  name: {", `key "parameters.other" has no value`},
		"an argument that is no parameter":         {"[name, homeDir]", "[homeDir]\n    arguments: [nam]", `command "greet": arguments lists "nam", the parameters are configFile, homeDir, name`},
		"an argument listed twice":                 {"[name, homeDir]", "[homeDir]\n    arguments: [name, name]", `command "greet": arguments lists "name" twice`},
		"an argument that is also a flag":          {"[name, homeDir]", "[name, homeDir]\n    arguments: [name]", `command "greet": parameters and arguments both list "name", one value has one spelling, so keep one of them`},
		"a boolean as an argument":                 {readOnlyTool, strings.NewReplacer("type: string, default: world", "type: boolean, default: false", "[name, homeDir]", "[homeDir]\n    arguments: [name]").Replace(readOnlyTool), `command "greet": the argument "name" is a boolean, a word without a flag does not say which value it turns on, so list it in parameters`},
		"a list before another argument":           {readOnlyTool, strings.NewReplacer("type: string, default: world", "type: array, items: { type: string }", "parameters: [name, homeDir]", "arguments: [name, homeDir]").Replace(readOnlyTool), `command "greet": the argument "name" takes every word that follows, so it stands in the last place`},
		"a map before another argument":            {readOnlyTool, strings.NewReplacer("type: string, default: world", "type: object, additionalProperties: { type: string }", "parameters: [name, homeDir]", "arguments: [name, homeDir]").Replace(readOnlyTool), `command "greet": the argument "name" takes every word that follows, so it stands in the last place`},
		"an optional argument before a required":   {"parameters: [name, homeDir]", "arguments: [name, homeDir]", `command "greet": the argument "name" has a default and "homeDir" has none, so put "homeDir" first`},
		"a preview that also lists arguments":      {"parameters: [name, homeDir]", "arguments: [name]\n    preview: write", `command "greet": it carries preview, so the parameters, the arguments and the ports come from the command "write"`},
		"an empty default of a directory":          {"x-env: HOME, ", `x-env: HOME, default: "", `, `mapping key "homeDir": default "" is empty`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc := strings.Replace(readOnlyTool, test.old, test.new, 1)
			if doc == readOnlyTool {
				t.Fatalf("the case changes nothing, %q is missing", test.old)
			}

			_, err := clirust.Generate([]byte(doc), clirust.Options{Tool: "demo"})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}
