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

package configgen_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
)

const secretText = "hunter2-of-the-user"

const secretSpec = `
apiKey:
  type: string
  x-secret: true
greeting:
  type: string
  default: hello
pause:
  type: string
  format: duration
  default: 5s
quiet:
  type: boolean
  default: false
size:
  type: integer
  default: 1
token:
  type: string
  minLength: 12
  x-secret: true
configFile:
  type: string
  format: config-file
  default: "{homeDir}/config.yaml"
homeDir:
  type: string
  x-env: DEMO_HOME
names:
  type: object
  additionalProperties:
    type: string
  default: {}
pace:
  type: string
  enum:
    - calm
    - loud
  default: calm
words:
  type: array
  items:
    type: string
  default: []
`

const debugMain = `mod config;

fn main() {
    let args: Vec<String> = std::env::args().skip(1).collect();

    match config::DemoConfig::load(&args) {
        Ok(config) => println!("{config:?} {}", config.json()),
        Err(error) => {
            eprintln!("{error}");
            eprintln!("{error:?}");
            std::process::exit(1);
        }
    }
}
`

const debugGoMain = `package main

import (
	"encoding/json"
	"fmt"
	"os"
)

func main() {
	config, err := LoadDemoConfig(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Fprintf(os.Stderr, "%#v\n", err)
		os.Exit(1)
	}

	text, err := config.JSON()
	plain, _ := json.Marshal(config)
	fmt.Println(config, text, err, string(plain))
	fmt.Printf("%v %+v %#v %s\n", config, config, config, config)
}
`

const debugPythonMain = `import sys
import traceback

from config import ConfigError, DemoConfig

try:
    config = DemoConfig.load(sys.argv[1:])
except ConfigError:
    traceback.print_exc()
    sys.exit(1)

print(config, repr(config), config.json())
`

const debugTypeScriptMain = `import { demoConfigJson, loadDemoConfig } from "./config.ts";

try {
  const config = loadDemoConfig(process.argv.slice(2));
  console.log(config, JSON.stringify(config), demoConfigJson(config));
} catch (error) {
  console.error(error);
  process.exit(1);
}
`

var debugMains = mains{golang: debugGoMain, python: debugPythonMain, typeScript: debugTypeScriptMain}

type secretRun struct {
	name string
	file string
	env  []string
	args []string
	want string
}

func (r secretRun) check(t *testing.T, command ...string) {
	t.Helper()

	home := t.TempDir()
	if r.file != "" {
		writeFiles(t, home, map[string]string{"config.yaml": r.file})
	}

	cmd := exec.Command(command[0], append(command[1:], r.args...)...)
	cmd.Env = append(append(os.Environ(), "DEMO_HOME="+home, "NODE_NO_WARNINGS=1"), r.env...)

	out, _ := cmd.CombinedOutput()

	if strings.Contains(string(out), secretText) {
		t.Errorf("the output shows the secret\n%s", out)
	}

	if !strings.Contains(string(out), r.want) {
		t.Errorf("the output misses %s\n%s", r.want, out)
	}
}

var secretRunsOfEveryLanguage = []secretRun{
	{
		name: "a resolved config shows the word hidden",
		env:  []string{"DEMO_API_KEY=" + secretText, "DEMO_GREETING=shown"},
		want: `"greeting":"shown"`,
	},
	{
		name: "a secret in the flag of a number",
		args: []string{"--api-key=" + secretText, "--size=" + secretText},
		want: "parsing size hidden as int",
	},
	{
		name: "a secret in the variable of a boolean",
		args: []string{"--api-key=" + secretText},
		env:  []string{"DEMO_QUIET=" + secretText},
		want: "parsing quiet hidden as bool",
	},
	{
		name: "a secret in the flag of a duration",
		args: []string{"--api-key=" + secretText, "--pause=" + secretText},
		want: "parsing pause hidden as duration",
	},
	{
		name: "a value glued to the name of its flag",
		args: []string{"--api-key" + secretText},
		want: "checking flags: the name of an unknown flag is hidden, the flags are --api-key, ",
	},
	{
		name: "a secret in the place of a flag",
		args: []string{"--api-key=" + secretText, "--" + secretText},
		want: "checking flags: the name of an unknown flag is hidden, the flags are --api-key, ",
	},
	{
		name: "a secret with seven characters",
		args: []string{"--api-key=1234567"},
		want: "the secret is shorter than 8 characters, a short text is easy to guess and can stand inside an ordinary word",
	},
	{
		name: "a secret with eight characters that need more bytes",
		args: []string{"--api-key=éééééééé"},
		want: `"apiKey":"hidden"`,
	},
	{
		name: "a secret below the length that its author demands",
		args: []string{"--api-key=" + secretText, "--token=12345678901"},
		want: "the secret is shorter than 12 characters",
	},
	{
		name: "an optional secret that is set to nothing",
		args: []string{"--api-key=" + secretText, "--token="},
		want: `"token":"hidden"`,
	},
}

func TestNoLoaderPrintsASecret(t *testing.T) {
	t.Parallel()

	spec := specOf(secretSpec) + "      required:\n        - apiKey\n        - homeDir\n"
	key := []string{"--api-key=" + secretText}

	loaders := otherLoaders(t, spec, debugMains)
	loaders[configgen.LangRust] = []string{buildCrate(t, demoManifest, debugMain, emitted(t, configgen.LangRust, spec))}

	t.Run("a debug print in rust", func(t *testing.T) {
		secretRun{args: append(key, "--token="+secretText), want: `DemoConfig { api_key: hidden, config_file: "`}.check(t, loaders[configgen.LangRust]...)
	})

	runs := append([]secretRun{
		{name: "a debug print", args: append(key, "--token="+secretText), want: `"token":"hidden"`},
		{name: "a secret from the file", file: "apiKey: " + secretText + "\ntoken: " + secretText + "\n", want: `"token":"hidden"`},
		{name: "a second entry for a secret", args: key, file: "apiKey: " + secretText + "\napiKey: " + secretText + "\n", want: "line 2 column 1: the text is hidden"},
		{name: "a second name in a map", args: key, file: "names:\n  " + secretText + ": a\n  " + secretText + ": b\n", want: "line 3 column 3: the text is hidden"},
		{name: "a second name in the flags of a map", args: append(key, "--names="+secretText+"=a", "--names="+secretText+"=b"), want: "parsing names hidden as map"},
		{name: "an alias with the name of a secret", args: key, file: "greeting: *" + secretText + "\n", want: "the text is hidden, because the file can hold apiKey, token"},
		{name: "a tag with the name of a secret", args: key, file: "size: !!int " + secretText + "\n", want: "the text is hidden"},
		{name: "a file that is not UTF-8", args: key, file: "greeting: " + secretText + "\xff\n", want: "reading config file {homeDir}/config.yaml: "},
		{name: "a secret in the variable of a choice", args: key, env: []string{"DEMO_PACE=" + secretText}, want: "reading pace from DEMO_PACE: parsing pace hidden: the values are calm, loud"},
		{name: "a secret in the place of a map", args: append(key, "--names="+secretText), want: "parsing names hidden as map"},
		{name: "a secret beside an empty word", args: append(key, "--words="+secretText, "--words="), want: "parsing words hidden as list: an entry of a repeated flag is empty"},
		{name: "a secret in the entry of a number", args: key, file: "size: " + secretText + "\n", want: `entry "size": parsing size hidden as int`},
		{name: "a secret in the entry of a choice", args: key, file: "pace: " + secretText + "\n", want: `entry "pace": parsing pace hidden: the values are calm, loud`},
		{name: "a secret in the entry of a boolean", args: key, file: "quiet: " + secretText + "\n", want: `entry "quiet": parsing quiet hidden as bool`},
		{name: "a secret in the entry of a duration", args: key, file: "pause: " + secretText + "\n", want: `entry "pause": parsing pause hidden as duration`},
		{name: "an empty list entry", args: key, env: []string{"DEMO_WORDS=" + secretText + ",,b"}, want: "parsing words hidden as list"},
		{name: "a text where a list belongs", args: key, file: "greeting: a\nwords: " + secretText + "\n", want: "line 2 column 8: the text is hidden, because the file can hold apiKey, token"},
		{name: "a missing space after the colon", file: "apiKey:" + secretText + "\n", want: "line 1 column 1: the text is hidden"},
		{name: "a quote that never ends", file: "apiKey: \"" + secretText + "\n", want: "the text is hidden"},
		{name: "an unknown entry", args: key, file: "greeting: a\napiKye: " + secretText + "\n", want: "line 2 column 1: the name of an unknown entry is hidden, because the file can hold apiKey, token: the entries are apiKey, greeting, names, pace, pause, quiet, size, token, words"},
		{name: "an unknown entry with the name of a secret", args: key, file: secretText + ": a\n", want: "line 1 column 1: the name of an unknown entry is hidden"},
		{name: "a secret in the flag of the config file", args: append(key, "--config-file="+secretText), want: "reading config file from --config-file: "},
		{name: "a secret in the variable of the config file", args: key, env: []string{"DEMO_CONFIG_FILE=" + secretText}, want: "reading config file from DEMO_CONFIG_FILE: "},
		{name: "a wrong file at the default path", args: key, file: "size: a\n", want: `reading config file {homeDir}/config.yaml: entry "size"`},
	}, secretRunsOfEveryLanguage...)

	for language, command := range loaders {
		for _, run := range runs {
			t.Run(run.name+" in "+language, func(t *testing.T) { run.check(t, command...) })
		}
	}
}

func TestNoLoaderPrintsTheLoginOfAnAddress(t *testing.T) {
	t.Parallel()

	const (
		settings = "configFile:\n  type: string\n  format: config-file\n  default: \"{homeDir}/config.yaml\"\n" +
			"homeDir:\n  type: string\n  x-env: DEMO_HOME\nsize:\n  type: integer\n  default: 1\nrepositories:" + listOfRepositories + "\n  default: []\n"
		address = "https://user:" + secretText + "@evil.com/x"
		inFile  = "reading config file "
	)

	spec := specOf(settings) + "      required:\n        - homeDir\n"
	loaders := otherLoaders(t, spec, plainMains)
	loaders[configgen.LangRust] = []string{buildCrate(t, demoManifest, emptyMain, emitted(t, configgen.LangRust, spec))}

	for language, command := range loaders {
		quote := `"`
		if language == configgen.LangPython {
			quote = `'`
		}

		for _, run := range []secretRun{
			{name: "a mistake beside the address", file: "repositories:\n  - namespace: a\n    address: " + address + "\n    adress: b\n", want: "line 4 column 5: "},
			{name: "an address in the place of the list", file: "repositories: " + address + "\n", want: inFile},
			{name: "an address in the place of an entry", file: "repositories:\n  - " + address + "\n", want: inFile},
			{name: "an address in the place of a name", file: address + ": a\n", want: "https://***@evil.com/x"},
			{name: "an address in the place of a name in an entry", file: "repositories:\n  - namespace: a\n    " + address + ": b\n", want: "https://***@evil.com/x"},
			{name: "an address in the place of a number", args: []string{"--size=" + address}, want: "https://***@evil.com/x"},
			{name: "an address in the place of a flag", args: []string{"--" + address, "a"}, want: "https://***@evil.com/x"},
			{name: "a token in the query", args: []string{"--size=https://evil.com/x?token=" + secretText}, want: "https://evil.com/x?***" + quote},
			{name: "a token in the fragment", args: []string{"--size=https://evil.com/x#" + secretText}, want: "https://evil.com/x?***" + quote},
			{name: "a password with a quote", args: []string{"--size=https://user:a'b" + secretText + "@evil.com/x"}, want: "https://***@evil.com/x"},
			{name: "an address without a login", args: []string{"--size=https://evil.com/x"}, want: quote + "https://evil.com/x" + quote},
		} {
			t.Run(run.name+" in "+language, func(t *testing.T) { run.check(t, command...) })
		}
	}

	t.Run("the traceback of an error in python", func(t *testing.T) {
		python, main := loaders[configgen.LangPython][0], loaders[configgen.LangPython][1]
		program := "import sys; sys.path.insert(0, " + configgen.Quote(filepath.Dir(main)) + "); from config import DemoConfig; DemoConfig.load(sys.argv[1:])"

		secretRun{args: []string{"--size=" + address}, want: "ConfigError: parsing size 'https://***@evil.com/x' as int"}.check(t, python, "-c", program)
	})
}

func TestALoaderWithoutASecretDerivesItsDebugOutput(t *testing.T) {
	body := emitted(t, configgen.LangRust, specOf("addr:\n  type: string"))

	if !strings.Contains(body, "#[derive(Debug, Clone, PartialEq)]\npub struct DemoConfig {") || strings.Contains(body, "hidden") {
		t.Fatalf("the loader changed although no key is secret\n%s", body)
	}
}
