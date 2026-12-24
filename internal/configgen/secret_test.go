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

const secretText = "hunter2"

const secretSpec = `
apiKey: { type: string, x-secret: true }
configFile: { type: string, format: config-file, default: "{homeDir}/config.yaml" }
delay: { type: string, format: duration, default: 5s, x-secret: true }
greeting: { type: string, default: hello }
homeDir: { type: string, x-env: DEMO_HOME }
labels: { type: object, additionalProperties: { type: string }, default: {}, x-secret: true }
loud: { type: boolean, default: false, x-secret: true }
mode: { type: string, enum: [fast, slow], default: fast, x-secret: true }
names: { type: object, additionalProperties: { type: string }, default: {} }
pace: { type: string, enum: [calm, loud], default: calm }
pause: { type: string, format: duration, default: 5s }
pin: { type: integer, default: 1, x-secret: true }
quiet: { type: boolean, default: false }
size: { type: integer, default: 1 }
tags: { type: array, items: { type: string }, default: [], x-secret: true }
words: { type: array, items: { type: string }, default: [] }
`

const plainSecretSpec = `
apiKey: { type: string, x-secret: true }
delay: { type: string, format: duration, default: 5s, x-secret: true }
greeting: { type: string, default: hello }
loud: { type: boolean, default: false, x-secret: true }
pause: { type: string, format: duration, default: 5s }
pin: { type: integer, default: 1, x-secret: true }
quiet: { type: boolean, default: false }
size: { type: integer, default: 1 }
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
		want: `"delay":"hidden","greeting":"shown"`,
	},
	{
		name: "a wrong number in a flag",
		args: []string{"--api-key=" + secretText, "--pin=" + secretText},
		want: "parsing pin hidden as int",
	},
	{
		name: "a wrong boolean in an environment variable",
		args: []string{"--api-key=" + secretText},
		env:  []string{"DEMO_LOUD=" + secretText},
		want: "parsing loud hidden as bool",
	},
	{
		name: "a wrong duration in a flag",
		args: []string{"--api-key=" + secretText, "--delay=" + secretText},
		want: "parsing delay hidden as duration",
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
		want: `api-key hidden`,
	},
}

func TestTheRustLoaderNeverPrintsASecret(t *testing.T) {
	bin := buildCrate(t, demoManifest, debugMain,
		emitted(t, configgen.LangRust, specOf(secretSpec)+"      required: [apiKey, homeDir]\n"))

	key := []string{"--api-key=" + secretText}

	for _, run := range append([]secretRun{
		{
			name: "a debug print",
			args: append(key, "--tags="+secretText, "--labels=a="+secretText),
			want: `DemoConfig { api_key: hidden, config_file: "`,
		},
		{name: "a secret in the place of a number", args: append(key, "--size="+secretText), want: "reading size from --size: parsing size hidden as int"},
		{name: "a secret in the variable of a choice", args: key, env: []string{"DEMO_PACE=" + secretText}, want: "reading pace from DEMO_PACE: parsing pace hidden: the values are calm, loud"},
		{name: "a secret in the place of a boolean", args: append(key, "--quiet="+secretText), want: "parsing quiet hidden as bool"},
		{name: "a secret in the place of a duration", args: append(key, "--pause="+secretText), want: "parsing pause hidden as duration"},
		{name: "a secret in the place of a map", args: append(key, "--names="+secretText), want: "parsing names hidden as map"},
		{name: "a secret beside an empty word", args: append(key, "--words="+secretText, "--words="), want: "parsing words hidden as list: an entry of a repeated flag is empty"},
		{name: "a secret in the entry of a number", args: key, file: "size: " + secretText + "\n", want: `entry "size": parsing size hidden as int`},
		{name: "a secret in the entry of a choice", args: key, file: "pace: " + secretText + "\n", want: `entry "pace": parsing pace hidden: the values are calm, loud`},
		{name: "a secret in the entry of a boolean", args: key, file: "quiet: " + secretText + "\n", want: `entry "quiet": parsing quiet hidden as bool`},
		{name: "a secret in the entry of a duration", args: key, file: "pause: " + secretText + "\n", want: `entry "pause": parsing pause hidden as duration`},
		{name: "a wrong choice", args: append(key, "--mode="+secretText), want: "parsing mode hidden: the values are fast, slow"},
		{name: "an empty list entry", args: key, env: []string{"DEMO_TAGS=" + secretText + ",,b"}, want: "parsing tags hidden as list"},
		{name: "a map entry with no name", args: append(key, "--labels="+secretText), want: "parsing labels hidden as map"},
		{name: "a wrong number in the file", args: key, file: "pin: " + secretText + "\n", want: `entry "pin": parsing pin hidden as int`},
		{name: "a wrong boolean in the file", args: key, file: "loud: " + secretText + "\n", want: `entry "loud": parsing loud hidden as bool`},
		{name: "a wrong duration in the file", args: key, file: "delay: " + secretText + "\n", want: `entry "delay": parsing delay hidden as duration`},
		{name: "a wrong choice in the file", args: key, file: "mode: " + secretText + "\n", want: `entry "mode": parsing mode hidden: the values are fast, slow`},
		{name: "a text where a list belongs", args: key, file: "greeting: a\ntags: " + secretText + "\n", want: "line 2 column 7: the text is hidden, because the file can hold apiKey, delay, labels, loud, mode, pin, tags"},
		{name: "a missing space after the colon", file: "apiKey:" + secretText + "\n", want: "line 1 column 1: the text is hidden"},
		{name: "a quote that never ends", file: "apiKey: \"" + secretText + "\n", want: "the text is hidden"},
		{name: "an unknown entry", args: key, file: "greeting: a\napiKye: " + secretText + "\n", want: `entry "apiKye": the entries are apiKey, delay, greeting, labels, loud, mode, names, pace, pause, pin, quiet, size, tags, words`},
		{name: "an unknown entry that starts with a secret", args: key, file: "apiKey" + secretText + ": a\n", want: `entry "apiKey hidden"`},
	}, secretRunsOfEveryLanguage...) {
		t.Run(run.name, func(t *testing.T) { run.check(t, bin) })
	}
}

func TestTheOtherLoadersNeverPrintASecret(t *testing.T) {
	spec := specOf(plainSecretSpec) + "      required: [apiKey]\n"
	root := t.TempDir()

	writeFiles(t, root, map[string]string{
		"go/go.mod":            "module demo\n\ngo 1.24\n",
		"go/main.go":           debugGoMain,
		"go/config.go":         strings.Replace(emitted(t, configgen.LangGo, spec), "\npackage config\n", "\npackage main\n", 1),
		"python/config.py":     emitted(t, configgen.LangPython, spec),
		"python/main.py":       debugPythonMain,
		"typescript/config.ts": emitted(t, configgen.LangTypeScript, spec),
		"typescript/main.ts":   debugTypeScriptMain,
	})

	bin := filepath.Join(root, "demo")
	run(t, filepath.Join(root, "go"), []string{"GOWORK=off"}, "go", "build", "-o", bin, ".")

	for language, command := range map[string][]string{
		configgen.LangGo:         {bin},
		configgen.LangPython:     {"python3", filepath.Join(root, "python", "main.py")},
		configgen.LangTypeScript: {"node", "--experimental-strip-types", filepath.Join(root, "typescript", "main.ts")},
	} {
		for _, run := range secretRunsOfEveryLanguage {
			t.Run(run.name+" in "+language, func(t *testing.T) { run.check(t, command...) })
		}
	}
}

func TestALoaderWithoutASecretDerivesItsDebugOutput(t *testing.T) {
	body := emitted(t, configgen.LangRust, specOf("addr: { type: string }"))

	if !strings.Contains(body, "#[derive(Debug, Clone, PartialEq)]\npub struct DemoConfig {") || strings.Contains(body, "hidden") {
		t.Fatalf("the loader changed although no key is secret\n%s", body)
	}
}
