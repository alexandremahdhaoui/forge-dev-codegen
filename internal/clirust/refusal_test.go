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
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/clirust"
)

const (
	readOnlyTool = `
parameters:
  homeDir:
    type: string
    format: directory
    x-env: HOME
    description: Home directory
  name:
    type: string
    default: world
    description: Name to greet
commands:
  greet:
    description: Print a greeting
    parameters:
      - name
      - homeDir
    calls: Greeting.greet
    print: "{text}"
`

	program = `
settings:
  configFile:
    default: /etc/demo.yaml
  dataDir:
    type: string
    format: directory
    default: /srv
    description: Data
types:
  Answer:
    code:
      type: string
      x-secret: true
    guest: Guest
    isNew: boolean
    text: string
    topic:
      optional: string
  Guest:
    homeDir: string
    name: string
  Light:
    enum:
      - bright
      - dark
  Room:
    homeDir: string
    light: Light
  Vault:
    homeDir: string
    name:
      type: string
      x-secret: true
controllers:
  Greeting:
    methods:
      dim:
        input: Room
      greet:
        input: Guest
        answer: Answer
      hide:
        input: Vault
      isNew:
        input: Guest
        answer: boolean
      list:
        input: Guest
        answer:
          list: Answer
      mine:
        subject: true
        answer: Answer
      ping:
        answer: Answer
      say:
        input: Guest
      watch:
        stream: Answer
login:
  adapters:
    - secret
`

	greets     = "    calls: Greeting.greet\n    print: \"{text}\"\n"
	lists      = "    parameters:\n      - name\n      - homeDir\n"
	listsHome  = "    parameters:\n      - homeDir\n"
	nameToRead = "  name:\n    type: string\n    default: world\n    description: Name to greet\n"
	cargoFile  = "[package]\nname = \"demo\"\n\n[dependencies]\nclap = \"4\"\nthiserror = \"2\"\n"
)

func readOnlyWith(pairs ...string) string { return strings.NewReplacer(pairs...).Replace(readOnlyTool) }

func generateIn(t *testing.T, doc, crates, declared string) error {
	t.Helper()

	root := t.TempDir()
	write(t, root, "Cargo.toml", crates)
	write(t, root, "controllers.yaml", declared)
	write(t, root, "src/driver/cli/cli.yaml", doc)

	_, err := clirust.Generate([]byte(doc), clirust.Options{Tool: "demo", SrcDir: filepath.Join(root, "src/driver/cli")})

	return err
}

func TestTheDocumentThatTheRefusalsChangeIsRight(t *testing.T) {
	if err := generateIn(t, readOnlyTool, cargoFile, program); err != nil {
		t.Fatal(err)
	}
}

func TestThePathOfTheConfigFileNeedsItsHomeDirectoryAsAFlag(t *testing.T) {
	usual := strings.Replace(program, "  configFile:\n    default: /etc/demo.yaml\n", "", 1)

	if err := generateIn(t, readOnlyTool, cargoFile, usual); err != nil {
		t.Fatalf("a home directory as a flag is refused: %v", err)
	}

	err := generateIn(t, readOnlyWith(lists, "    arguments:\n      - homeDir\n      - name\n"), cargoFile, usual)

	const want = `command "greet": arguments lists "homeDir", and the path of the config file needs --home-dir as a flag of the whole tool`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got  %v\nwant %s", err, want)
	}
}

func TestADriverForCommandsNeedsItsCratesAndItsPlace(t *testing.T) {
	err := generateIn(t, readOnlyTool, strings.Replace(cargoFile, "clap = \"4\"\n", "", 1), program)
	if err == nil || !strings.Contains(err.Error(), "a driver for commands needs the crates clap, thiserror") {
		t.Errorf("a missing crate gives %v", err)
	}

	root := t.TempDir()
	write(t, root, "Cargo.toml", cargoFile)
	write(t, root, "controllers.yaml", program)

	_, err = clirust.Generate([]byte(readOnlyTool), clirust.Options{Tool: "demo", SrcDir: filepath.Join(root, "src/cli")})
	if err == nil || !strings.Contains(err.Error(), "src/driver") {
		t.Errorf("a wrong directory gives %v", err)
	}
}

func TestADeclarationThatGeneratesNothingIsRefusedByName(t *testing.T) {
	t.Parallel()

	const (
		documentKeys  = "the keys are commands, parameters"
		commandKeys   = "the keys are arguments, calls, description, disableFlagParsing, exitCode, exitCodeWhenPrinted, formatting, mcp, parameters, preview, print"
		parameterKeys = "the keys are additionalProperties, default, description, enum, format, items, minLength, shortFlag, type, x-env, x-secret"
		list          = "type: array\n    items:\n      type: string"
		argumentName  = "    arguments:\n      - name\n"
		namesTwoWords = argumentName + "      - homeDir\n"

		forceWithoutACommand = "  force:\n    type: boolean\n    default: false\n    description: Go on\n  name:\n"
	)

	for name, test := range map[string]struct{ old, new, want string }{
		"a command without a method":                {"    calls: Greeting.greet\n", "", `command "greet": calls is missing, name the method that the command runs, such as calls: Controller.method`},
		"a method that does not exist":              {"Greeting.greet", "Greeting.gret", `command "greet": calls: controller Greeting has no method gret, the methods are dim, greet, hide, isNew, list, mine, ping, say, watch`},
		"a controller that does not exist":          {"Greeting.greet", "Greting.greet", `command "greet": calls: controllers.yaml has no controller Greting, the controllers are Greeting`},
		"a method that needs a subject":             {"Greeting.greet", "Greeting.mine", `command "greet": Greeting.mine needs a subject, and a command has no ticket`},
		"a method that answers a stream":            {"Greeting.greet", "Greeting.watch", `command "greet": Greeting.watch answers a stream, and a command prints one finished answer`},
		"a method that answers a boolean":           {"Greeting.greet", "Greeting.isNew", `command "greet": Greeting.isNew answers boolean, and print shows the fields of an answer, answer a name below types`},
		"an answer that nobody prints":              {"    print: \"{text}\"\n", "", `command "greet": print is missing, Greeting.greet answers Answer, and print gives the line of the terminal, such as print: "{isNew}"`},
		"a line for a method without an answer":     {"Greeting.greet", "Greeting.say", `command "greet": it carries print, and Greeting.say answers nothing`},
		"a line with an unknown field":              {"{text}", "{txt}", `command "greet": print names {txt}, the fields of Answer are code, guest, isNew, text, topic`},
		"a line with a secret":                      {"{text}", "{code}", `command "greet": print names {code}, and Answer.code is a secret`},
		"a line with a type":                        {"{text}", "{guest}", `command "greet": print names {guest}, and Answer.guest is Guest, a line shows a text, a number, a boolean or an enum`},
		"a line with a field that may be missing":   {"{text}", "{topic}", `command "greet": print names {topic}, and Answer.topic is optional of string, a line shows a text, a number, a boolean or an enum`},
		"a line with an open brace":                 {"{text}", "{text", `command "greet": the print holds a brace that surrounds no name, a value is written as {title}`},
		"a line with two lines":                     {"{text}", `{text}\n`, `command "greet": the print holds a line break or another control character`},
		"an exit code without a list":               {greets, greets + "    exitCodeWhenPrinted: 1\n", `command "greet": it carries exitCodeWhenPrinted, and only a method that answers a list can print nothing`},
		"an exit code that a shell uses":            {greets, strings.Replace(greets, "greet", "list", 1) + "    exitCodeWhenPrinted: 126\n", `command "greet": exitCodeWhenPrinted is 126, the codes are 1 to 125, because 0 means the same as no key and a shell uses the others itself`},
		"a parameter without a field":               {readOnlyTool, readOnlyWith("  name:\n", "  short:\n    type: string\n    description: a\n  name:\n", "      - name\n", "      - short\n      - name\n"), `command "greet": it reads the parameter short, and Guest has no field with this name, the fields are homeDir, name`},
		"a field without a parameter":               {readOnlyTool, readOnlyWith(nameToRead, "", "      - name\n", ""), `command "greet": Guest.name gets no value, give the command a parameter with this name`},
		"a parameter for a method without an input": {"Greeting.greet", "Greeting.ping", `command "greet": it reads the parameter homeDir, and the method takes no input`},
		"a parameter of another type":               {"type: string\n    default: world", "type: integer\n    default: 1", `command "greet": the parameter name is integer, and Guest.name is string`},
		"a choice for a field with any text":        {"default: world", "default: a\n    enum:\n      - a\n      - b", `command "greet": the parameter name is one of a, b, and Guest.name is string, declare a type with enum in controllers.yaml`},
		"a list of objects as an argument":          {readOnlyTool, readOnlyWith("type: string\n    default: world", "type: array\n    default: []\n    items:\n      type: object\n      required:\n        - a\n      properties:\n        a:\n          type: string", "    parameters:\n      - name\n", "    arguments:\n      - name\n    parameters:\n"), `command "greet": the argument "name" is a list of objects, and only the config file can set such a list, so list it in parameters`},
		"any text for a field with a choice":        {readOnlyTool, readOnlyWith("  name:\n", "  light:\n", "      - name\n", "      - light\n", greets, "    calls: Greeting.dim\n"), `command "greet": the parameter light takes any text, and Room.light is one of bright, dark, give the parameter an enum`},
		"a choice that the field does not have":     {readOnlyTool, readOnlyWith("  name:\n", "  light:\n", "default: world", "default: dark\n    enum:\n      - blue\n      - dark", "      - name\n", "      - light\n", greets, "    calls: Greeting.dim\n"), `command "greet": the parameter light has the value "blue", and Light has only bright, dark`},
		"an open field for a secret parameter":      {"default: world", "x-secret: true", `command "greet": the parameter name and Guest.name differ, x-secret: true stands on both or on none`},
		"an open parameter for a secret field":      {greets, "    calls: Greeting.hide\n", `command "greet": the parameter name and Vault.name differ, x-secret: true stands on both or on none`},
		"a parameter with the name of a setting":    {"  name:\n", "  dataDir:\n    type: string\n    description: a\n  name:\n", `parameter "dataDir": controllers.yaml declares a setting with the same name, rename one of them`},
		"the path of the config file":               {"  name:\n", "  configFile:\n    default: /a\n  name:\n", `parameter "configFile": the line belongs below settings in controllers.yaml, because every command and every server reads the file`},
		"a home directory from another variable":    {"    x-env: HOME\n", "", `parameter "homeDir": it needs x-env: HOME, the usual path of the config file starts with the home directory`},
		"a config file of the commands":             {"  name:\n", "  file:\n    type: string\n    format: config-file\n    default: /a\n    description: a\n  name:\n", `parameter "file": format "config-file" generates nothing, the formats are directory, duration, file, program`},
		"an exit code that says nothing":            {greets, strings.Replace(greets, "greet", "list", 1) + "    exitCodeWhenPrinted: 0\n", `command "greet": exitCodeWhenPrinted is 0, the codes are 1 to 125, because 0 means the same as no key and a shell uses the others itself`},
		"a preview that also lists parameters":      {greets, "    preview: write\n", `command "greet": it carries preview, so everything else than the description and mcp comes from the command "write"`},
		"a preview that also calls a method":        {lists, "    preview: write\n", `command "greet": it carries preview, so everything else than the description and mcp comes from the command "write"`},
		"a tool for agents without its crate":       {greets, greets + "    mcp:\n      enabled: true\n      readOnly: true\n", `a tool for agents needs the crates serde_json`},
		"a port of a command":                       {lists, lists + "    ports:\n      - GreetingStore\n", `command "greet": unknown key "ports", ` + commandKeys},
		"an error of the commands":                  {"commands:", "errors:\n  noName: a\ncommands:", `unknown key "errors", ` + documentKeys},
		"an unknown key of the document":            {"parameters:\n  homeDir", "version: 1\nparameters:\n  homeDir", `unknown key "version", ` + documentKeys},
		"an unknown key of a command":               {"description: Print a greeting", "description: Print a greeting\n    alias: hi", `command "greet": unknown key "alias", ` + commandKeys},
		"an unknown key of a parameter":             {"default: world", "default: world\n    x-flag: who", `parameter "name": unknown key "x-flag", ` + parameterKeys},
		"a key without a value":                     {"description: Print a greeting", "description:", `command "greet": key "description" has no value`},
		"a key that appears twice":                  {"commands:\n", "commands: {}\ncommands:\n", `mapping key "commands" already defined at line`},
		"no command":                                {"commands:\n  greet:\n    description: Print a greeting\n" + lists + greets, "commands: {}\n", "commands is empty, a tool has at least one command"},
		"an unknown parameter name":                 {lists, lists + "      - nam\n", `command "greet": it lists the parameter "nam", the parameters are homeDir, name`},
		"a parameter listed twice":                  {lists, lists + "      - name\n", `command "greet": it lists the parameter "name" twice`},
		"a parameter without a description":         {"    description: Name to greet\n", "", `parameter "name": it has no description, --help prints the description`},
		"a command without a description":           {"    description: Print a greeting\n", "", `command "greet": it has no description, --help prints the description`},
		"the parameter that the generator adds":     {"  name:\n", "  stateDir:\n    type: string\n    description: a\n  name:\n", `parameter "stateDir": the name is reserved, the generator adds it to every tool that changes something`},
		"a force without a default":                 {"  name:\n", "  force:\n    type: boolean\n    description: a\n  name:\n", `parameter "force": it needs type: boolean and default: false, because only the flag --force turns it on`},
		"a force that is always on":                 {"  name:\n", "  force:\n    type: boolean\n    default: true\n    description: a\n  name:\n", `parameter "force": it needs type: boolean and default: false, because only the flag --force turns it on`},
		"a force that is a text":                    {"  name:\n", "  force:\n    type: string\n    default: false\n    description: a\n  name:\n", `parameter "force": it needs type: boolean and default: false, because only the flag --force turns it on`},
		"a force without a description":             {"  name:\n", "  force:\n    type: boolean\n    default: false\n  name:\n", `parameter "force": it has no description, --help prints the description`},
		"a force with a variable":                   {"  name:\n", strings.TrimSuffix(forceWithoutACommand, "  name:\n") + "    x-env: FORCE\n  name:\n", `parameter "force": unknown key "x-env", the keys are default, description, type`},
		"a force that no command lists":             {"  name:\n", forceWithoutACommand, `parameter "force": no command lists it, list it below parameters of each command whose method reads it`},
		"a force that the method does not read":     {readOnlyTool, readOnlyWith("  name:\n", forceWithoutACommand, "      - name\n", "      - name\n      - force\n"), `command "greet": it reads the parameter force, and Guest has no field with this name, the fields are homeDir, name`},
		"a force without a flag":                    {readOnlyTool, readOnlyWith("  name:\n", forceWithoutACommand, "    calls:", "    arguments:\n      - force\n    calls:"), `command "greet": the argument "force" is a boolean`},
		"the command of the servers":                {"  greet:", "  serve:", `command "serve": the name is reserved, hexagonal-rust adds it to every tool with a server`},
		"a parameter name that is not camel case":   {"  name:\n", "  a-name:\n", `parameter "a-name": the name is not camel case`},
		"a command name that is not kebab case":     {"  greet:", "  Greet:", `command "Greet": the name is not one or two words in kebab case`},
		"a secret with a default":                   {"default: world", "default: world\n    x-secret: true", `parameter "name": it carries x-secret and a default, git holds no secret`},
		"a directory that is no text":               {"type: string\n    format: directory", "type: integer\n    format: directory", `parameter "homeDir": format directory needs type: string and no enum`},
		"an unknown format":                         {"format: directory", "format: folder", `format "folder" generates nothing`},
		"a default that names no parameter":         {"default: world", `default: "{nam}"`, `mapping key "name": default "{nam}" names "nam"`},
		"a preview of a command that only prints":   {"  greet:", "  show:\n    description: a\n    preview: greet\n  greet:", `command "show": preview names "greet", which is no command that changes something`},
		"a preview of an unknown command":           {"  greet:", "  show:\n    description: a\n    preview: gret\n  greet:", `command "show": preview names "gret", which is no command that changes something`},
		"an empty list of parameters":               {"  greet:", "  ping:\n    description: a\n    parameters: []\n  greet:", `command "ping": parameters lists no value`},
		"a secret that is no secret":                {"default: world", "default: world\n    x-secret: false", `parameter "name": key "x-secret" is false, a missing key means the same, so remove it`},
		"a description of only spaces":              {"description: Name to greet", `description: "  "`, `parameter "name": key "description" has no value`},
		"a boolean as a description":                {"description: Print a greeting", "description: true", `command "greet": key "description" holds a boolean, it takes a text, so put it in quotes`},
		"a format of another generator":             {"default: world", "default: world\n    format: date", `parameter "name": format "date" generates nothing, the formats are directory, duration, file, program`},
		"a file that is no text":                    {"type: string\n    default: world", "type: integer\n    format: file", `parameter "name": format file needs type: string and no enum`},
		"a file for a field with another type":      {"default: world", "format: file", `command "greet": the parameter name is a file, and Guest.name is string, declare a type in controllers.yaml with only the fields content: bytes and path: string`},
		"two files of one command":                  {readOnlyTool, readOnlyWith("default: world", "format: file", "format: directory", "format: file"), `command "greet": the parameters homeDir, name are files, and a command reads one file, because only one can come from the standard input`},
		"a file that no command lists":              {"  name:\n", "  other:\n    type: string\n    format: file\n    description: a\n  name:\n", `parameter "other": it is a file, and no command lists it, list it below parameters or arguments of the command that reads the file`},
		"an enum value that Rust cannot name":       {"default: world", "default: a\n    enum:\n      - a\n      - 1st", `key "name": enum value "1st" gives no Rust variant name`},
		"a parameter that Rust cannot name":         {"  name:\n", "  self:\n    type: string\n    description: a\n  name:\n", `key "self": the name gives no field of a Rust struct`},
		"a secret that may be too short":            {"default: world", "minLength: 7\n    x-secret: true", `parameter "name": minLength 7 is too short, a config secret has at least 8 characters`},
		"a shortest length of an ordinary text":     {"default: world", "minLength: 9", `parameter "name": minLength needs x-secret: true, the key demands a longer secret`},
		"a secret directory":                        {"x-env: HOME\n", "x-env: HOME\n    x-secret: true\n", `parameter "homeDir": x-secret needs type: string without enum and without format`},
		"a secret duration":                         {"default: world", "format: duration\n    x-secret: true", `parameter "name": x-secret needs type: string without enum and without format`},
		"a secret choice among listed values":       {"default: world", "enum:\n      - a\n      - b\n    x-secret: true", `parameter "name": x-secret needs type: string without enum and without format`},
		"a secret boolean":                          {"type: string\n    default: world", "type: boolean\n    x-secret: true", `parameter "name": x-secret needs type: string without enum and without format`},
		"a secret list":                             {"type: string\n    default: world", list + "\n    x-secret: true", `parameter "name": x-secret needs type: string without enum and without format`},
		"a variable that no shell can set":          {"default: world", "default: world\n    x-env: 'A B=\"c'", `x-env "A B=\"c" is no name of an environment variable`},
		"a second document":                         {"commands:", "---\ncommands:", "the file holds a second document after ---, one file is one document"},
		"a number in the list of parameters":        {"      - homeDir\n", "      - 5\n", `command "greet": key "parameters[1]" holds a number, it takes a text, so put it in quotes`},
		"a parameter without a declaration":         {"  name:\n", "  other:\n  name:\n", `parameter "other": it has no value`},
		"an argument that is no parameter":          {lists, listsHome + "    arguments:\n      - nam\n", `command "greet": arguments lists "nam", the parameters are homeDir, name`},
		"an argument listed twice":                  {lists, listsHome + argumentName + "      - name\n", `command "greet": arguments lists "name" twice`},
		"an argument that is also a flag":           {lists, lists + argumentName, `command "greet": parameters and arguments both list "name", one value has one spelling, so keep one of them`},
		"a boolean as an argument":                  {readOnlyTool, readOnlyWith("type: string\n    default: world", "type: boolean\n    default: false", lists, listsHome+argumentName), `command "greet": the argument "name" is a boolean, a word without a flag does not say which value it turns on, so list it in parameters`},
		"a list before another argument":            {readOnlyTool, readOnlyWith("type: string\n    default: world", list, lists, namesTwoWords), `command "greet": the argument "name" takes every word that follows, so it stands in the last place`},
		"a map before another argument":             {readOnlyTool, readOnlyWith("type: string\n    default: world", "type: object\n    additionalProperties:\n      type: string", lists, namesTwoWords), `command "greet": the argument "name" takes every word that follows, so it stands in the last place`},
		"an optional argument before a required":    {lists, namesTwoWords, `command "greet": the argument "name" has a default and "homeDir" has none, so put "homeDir" first`},
		"a short flag of two letters":               {"default: world", "default: world\n    shortFlag: na", `parameter "name": shortFlag is "na", a short flag is one letter, such as shortFlag: f`},
		"a short flag without a letter":             {"default: world", "default: world\n    shortFlag: \"1\"", `parameter "name": shortFlag is "1", a short flag is one letter, such as shortFlag: f`},
		"an empty short flag":                       {"default: world", "default: world\n    shortFlag: \"\"", `parameter "name": `},
		"the short flag of the help":                {"default: world", "default: world\n    shortFlag: h", `parameter "name": shortFlag is "h", and the generator uses -h for --help, choose another letter`},
		"the short flag of the format":              {"default: world", "default: world\n    shortFlag: o", `parameter "name": shortFlag is "o", and the generator uses -o for --output, choose another letter`},
		"the short flag of the version":             {"default: world", "default: world\n    shortFlag: V", `parameter "name": shortFlag is "V", and the generator uses -V for --version, choose another letter`},
		"one short flag for two parameters":         {readOnlyTool, readOnlyWith("default: world", "default: world\n    shortFlag: n", "x-env: HOME\n", "x-env: HOME\n    shortFlag: n\n"), `command "greet": the parameters "homeDir" and "name" have the same short flag -n, give one of them another letter`},
		"a short flag of an argument":               {readOnlyTool, readOnlyWith("default: world", "default: world\n    shortFlag: n", lists, listsHome+argumentName), `parameter "name": it carries shortFlag, and no command takes the parameter as a flag`},
		"an empty default of a directory":           {"x-env: HOME\n", "x-env: HOME\n    default: \"\"\n", `parameter "homeDir": default "" is empty`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc := strings.Replace(readOnlyTool, test.old, test.new, 1)
			if doc == readOnlyTool {
				t.Fatalf("the case changes nothing, %q is missing", test.old)
			}

			err := generateIn(t, doc, cargoFile, program)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}
