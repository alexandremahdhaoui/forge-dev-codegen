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
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
)

const hostileTextSpec = `
greeting:
  type: string
  default: "a\rb\\c\"\t\x01"
  description: "one\nlet x = 1;\rlet y = 2; */ export const z = 3; /* \"\"\" \\"
`

const hostileTextJSON = `"greeting":"a\rb\\c\"\t\u0001"`

func TestATextOfTheSpecStaysATextInEveryLanguage(t *testing.T) {
	t.Parallel()

	spec := specOf(hostileTextSpec)

	t.Run(configgen.LangRust, func(t *testing.T) {
		body := emitted(t, configgen.LangRust, spec)
		if want := "    /// one let x = 1; let y = 2; */ export const z = 3; /* \"\"\" \\\n"; !strings.Contains(body, want) {
			t.Errorf("the output misses\n%s\n%s", want, body)
		}

		demoRun{stdout: []string{hostileTextJSON}}.check(t, buildCrate(t, emptyManifest, emptyMain, body), nil)
	})

	const docstring = "    greeting: str\n    \"\"\"one let x = 1; let y = 2; */ export const z = 3; /* \\\"\\\"\\\" \\\\\"\"\"\n"
	if body := emitted(t, configgen.LangPython, spec); !strings.Contains(body, docstring) {
		t.Errorf("the Python loader misses the description\n%s\n%s", docstring, body)
	}

	root := t.TempDir()
	bin := filepath.Join(root, "demo")

	writeFiles(t, root, map[string]string{
		"go/go.mod":            "module demo\n\ngo 1.24\n",
		"go/main.go":           debugGoMain,
		"go/config.go":         strings.Replace(emitted(t, configgen.LangGo, spec), "\npackage config\n", "\npackage main\n", 1),
		"python/config.py":     emitted(t, configgen.LangPython, spec),
		"python/main.py":       debugPythonMain,
		"typescript/config.ts": emitted(t, configgen.LangTypeScript, spec),
		"typescript/main.ts":   debugTypeScriptMain,
	})

	for language, command := range map[string][]string{
		configgen.LangGo:         {bin},
		configgen.LangPython:     {"python3", filepath.Join(root, "python", "main.py")},
		configgen.LangTypeScript: {"node", "--experimental-strip-types", filepath.Join(root, "typescript", "main.ts")},
	} {
		t.Run(language, func(t *testing.T) {
			if language == configgen.LangGo {
				run(t, filepath.Join(root, "go"), []string{"GOWORK=off"}, "go", "build", "-o", bin, ".")
			}

			secretRun{want: hostileTextJSON}.check(t, command...)
		})
	}
}

const strictSpec = `
apiKey:
  type: string
  x-secret: true
configFile:
  type: string
  format: config-file
  minLength: 1
  default: "{homeDir}/config.yaml"
greeting:
  type: string
  default: hello
homeDir:
  type: string
  minLength: 1
  x-env: DEMO_HOME
memo_store:
  type: string
  default: memory
note:
  type: string
  minLength: 1
waiting:
  type: string
  x-secret: true
  x-required-when:
    key: memo_store
    equals: vault
`

func TestEveryLoaderNamesTheKeyAndTheSourceOfAnEmptyOrMissingText(t *testing.T) {
	t.Parallel()

	spec := specOf(strictSpec) + "      required:\n        - apiKey\n        - homeDir\n"
	bin := buildCrate(t, demoManifest, emptyMain, emitted(t, configgen.LangRust, spec))
	others := otherLoaders(t, spec, plainMains)

	const short = "the secret is shorter than 8 characters"

	key := "--api-key=12345678"

	for _, run := range []demoRun{
		{name: "a missing key", stderr: "resolving apiKey: set it with --api-key, DEMO_API_KEY or the config file", library: "apiKey"},
		{name: "an empty flag", args: []string{"--api-key="}, stderr: "reading apiKey from --api-key: the value is empty", ownWords: true},
		{name: "an empty variable", env: []string{"DEMO_API_KEY="}, stderr: "reading apiKey from DEMO_API_KEY: the value is empty", ownWords: true},
		{name: "an empty entry", file: "apiKey: \"\"\n", stderr: `reading config file {homeDir}/config.yaml: entry "apiKey": the value is empty`},
		{name: "a short secret in a flag", args: []string{"--api-key=1234567"}, stderr: "reading apiKey from --api-key: " + short, ownWords: true},
		{name: "a short secret in a variable", env: []string{"DEMO_API_KEY=1234567"}, stderr: "reading apiKey from DEMO_API_KEY: " + short, ownWords: true},
		{name: "a secret from the file", file: "apiKey: \"12345678\"\n", stdout: []string{`"apiKey":"hidden"`}},
		{name: "a wrong entry for the home directory", args: []string{key}, file: "homeDir: /srv\n", stderr: `entry "homeDir": the path of this file depends on it, set it with --home-dir or DEMO_HOME`},
		{name: "a short secret in the file", file: "apiKey: \"1234567\"\n", stderr: `entry "apiKey": ` + short},
		{name: "an empty path of the config file", args: []string{key, "--config-file="}, stderr: "reading configFile from --config-file: the value is empty"},
		{name: "an empty home directory", args: []string{key}, env: []string{"DEMO_HOME="}, stderr: "reading homeDir from DEMO_HOME: the value is empty"},
		{name: "an ordinary text stays valid when it is empty", args: []string{key, "--greeting="}, stdout: []string{`"greeting":""`}},
		{name: "every entry of the file is spelled in camel case", args: []string{key}, file: "memoStore: disk\n", stdout: []string{`"memo_store":"disk"`}},
		{name: "another spelling of an entry", args: []string{key}, file: "memo_store: disk\n", stderr: "unknown entry, expected apiKey, greeting, memoStore, note, waiting. The entry is not shown because the file may contain apiKey, waiting"},
		{name: "a secret with four characters and eight bytes in a flag", args: []string{"--api-key=éééé"}, stderr: "reading apiKey from --api-key: " + short, ownWords: true},
		{name: "a secret with four characters and eight bytes in the file", file: "apiKey: éééé\n", stderr: `entry "apiKey": ` + short},
		{name: "an empty entry for a text that is never empty", args: []string{key}, file: "note: \"\"\n", stderr: `entry "note": the value is empty`},
		{name: "an empty waiting secret in the file that nobody needs", args: []string{key}, file: "waiting: \"\"\n", stdout: []string{`"waiting":"hidden"`}},
		{
			name:   "an empty waiting secret in the file that the choice needs",
			args:   []string{key, "--memo-store=vault"},
			file:   "waiting: \"\"\n",
			stderr: "resolving waiting when memo_store is vault: the secret is empty",
		},
	} {
		t.Run(run.name, func(t *testing.T) { run.check(t, bin, others) })
	}
}
