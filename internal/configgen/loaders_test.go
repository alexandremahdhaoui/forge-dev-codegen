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

package configgen_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
)

const loaderGoModule = `module demo

go 1.24

require gopkg.in/yaml.v3 v3.0.1
`

const loaderGoSums = `gopkg.in/check.v1 v0.0.0-20161208181325-20d25e280405/go.mod h1:Co6ibVJAznAaIkqp8huTwlJQCZ016jof/cbN4VW5Yz0=
gopkg.in/yaml.v3 v3.0.1 h1:fxVm/GzAzEWqLHuvctI91KS9hhNmmWOoWu0XTYJS7CA=
gopkg.in/yaml.v3 v3.0.1/go.mod h1:K4uyk7z7BCEPqu6E+C64Yfv1cQ7kz7rIZviUmN+EgEM=
`

const loaderGoMain = `package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

func main() {
	config, err := LoadDemoConfig(os.Args[1:])
	if err != nil {
		text := err.Error()
		if errors.Is(err, ErrMissingRequired) {
			text = strings.ReplaceAll(text, ": "+ErrMissingRequired.Error(), "")
		}

		fmt.Fprintln(os.Stderr, text)
		os.Exit(1)
	}

	text, err := config.JSON()
	if err != nil {
		panic(err)
	}

	withoutGoEscapes := strings.NewReplacer("\\u003c", "<", "\\u003e", ">", "\\u0026", "&")
	fmt.Println(withoutGoEscapes.Replace(text))
}
`

const loaderPythonMain = `import sys

from config import ConfigError, DemoConfig

try:
    config = DemoConfig.load(sys.argv[1:])
except ConfigError as error:
    print(error, file=sys.stderr)
    sys.exit(1)

print(config.json())
`

const loaderTypeScriptMain = `import { ConfigError, demoConfigJson, loadDemoConfig } from "./config.ts";

try {
  console.log(demoConfigJson(loadDemoConfig(process.argv.slice(2))));
} catch (error) {
  if (!(error instanceof ConfigError)) throw error;
  console.error(error.message);
  process.exit(1);
}
`

const loaderTypeScriptPackage = `{
  "name": "demo",
  "private": true,
  "type": "module",
  "dependencies": {
    "yaml": "2.9.1"
  },
  "devDependencies": {
    "@types/node": "24.10.1",
    "typescript": "5.9.3"
  }
}
`

const loaderTypeScriptConfig = `{
  "compilerOptions": {
    "target": "ES2023",
    "module": "ESNext",
    "moduleResolution": "Bundler",
    "lib": ["ES2023"],
    "strict": true,
    "noUncheckedIndexedAccess": true,
    "allowImportingTsExtensions": true,
    "noEmit": true,
    "skipLibCheck": true,
    "types": ["node"]
  }
}
`

type mains struct {
	golang     string
	python     string
	typeScript string
}

var plainMains = mains{golang: loaderGoMain, python: loaderPythonMain, typeScript: loaderTypeScriptMain}

func otherLoaders(t *testing.T, spec string, main mains) map[string][]string {
	t.Helper()

	root := t.TempDir()
	bin := filepath.Join(root, "demo")
	python := filepath.Join(root, "venv", "bin", "python")

	writeFiles(t, root, map[string]string{
		"go/go.mod":                loaderGoModule,
		"go/go.sum":                loaderGoSums,
		"go/main.go":               main.golang,
		"go/config.go":             strings.Replace(emitted(t, configgen.LangGo, spec), "\npackage config\n", "\npackage main\n", 1),
		"python/config.py":         emitted(t, configgen.LangPython, spec),
		"python/main.py":           main.python,
		"typescript/config.ts":     emitted(t, configgen.LangTypeScript, spec),
		"typescript/main.ts":       main.typeScript,
		"typescript/package.json":  loaderTypeScriptPackage,
		"typescript/tsconfig.json": loaderTypeScriptConfig,
	})

	run(t, filepath.Join(root, "go"), []string{"GOWORK=off"}, "go", "vet", ".")
	run(t, filepath.Join(root, "go"), []string{"GOWORK=off"}, "go", "build", "-o", bin, ".")
	run(t, root, nil, "uv", "venv", "--quiet", filepath.Join(root, "venv"))
	run(t, root, nil, "uv", "pip", "install", "--quiet", "--python", python, "pyyaml==6.0.3")
	run(t, filepath.Join(root, "typescript"), []string{"CI=true"}, "pnpm", "install", "--silent", "--ignore-workspace", "--no-lockfile")
	run(t, filepath.Join(root, "typescript"), nil, "pnpm", "exec", "tsc")

	return map[string][]string{
		configgen.LangGo:         {bin},
		configgen.LangPython:     {python, filepath.Join(root, "python", "main.py")},
		configgen.LangTypeScript: {"node", "--experimental-strip-types", filepath.Join(root, "typescript", "main.ts")},
	}
}

func TestTheGoLoaderOfEachKindOfKeyAloneCompilesWithoutUnusedCode(t *testing.T) {
	t.Parallel()

	const (
		file   = "file:\n  type: string\n  format: config-file\n"
		choice = "mode:\n  type: string\n  enum:\n    - \"%s\"\n    - \"1\"\n  default: \"1\"\n"
		secret = "key:\n  type: string\n  x-secret: true\n"
		list   = "tags:" + listOfTexts + "\n  default: []\n"
		names  = "labels:" + mapOfTexts + "\n  default: {}\n"
		filled = "name:\n  type: string\n  minLength: 1\n"
	)

	for name, spec := range map[string]string{
		"a choice":                            choice,
		"a choice beside a secret":            choice + secret,
		"a config file":                       file,
		"a config file below a directory":     file + "  default: \"{home}/a\"\nhome:\n  type: string\n",
		"a config file with a choice":         file + choice,
		"a config file with a list":           file + list,
		"a config file with a map":            file + names,
		"a config file with a secret":         file + secret,
		"a config file with some objects":     file + "repositories:" + listOfRepositories + "\n  default: []\n",
		"a config file with a text":           file + filled,
		"a list":                              list,
		"a map":                               names,
		"a text that is never empty":          filled,
		"a waiting list on a value in quotes": "mode:\n  type: string\ntags:" + listOfTexts + "\n  default: []\n  x-required-when:\n    key: mode\n    equals: '\"%s'\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()

			writeFiles(t, root, map[string]string{
				"go.mod":    loaderGoModule,
				"go.sum":    loaderGoSums,
				"main.go":   loaderGoMain,
				"config.go": strings.Replace(emitted(t, configgen.LangGo, specOf(spec)), "\npackage config\n", "\npackage main\n", 1),
			})
			run(t, root, []string{"GOWORK=off"}, "go", "vet", ".")
		})
	}
}

func (r demoRun) checkAgainst(t *testing.T, rust answer, other answer) {
	t.Helper()

	if rust.failed != other.failed || rust.stdout != other.stdout {
		t.Errorf("the answers differ\nrust  %+v\nother %+v", rust, other)

		return
	}

	if !r.ownWords && r.sharedPartOf(t, rust.stderr) != r.sharedPartOf(t, other.stderr) {
		t.Errorf("the refusals differ\nrust  %s\nother %s", rust.stderr, other.stderr)
	}
}

func (r demoRun) sharedPartOf(t *testing.T, refusal string) string {
	t.Helper()

	if r.library == "" {
		return refusal
	}

	shared, _, found := strings.Cut(refusal, r.library)
	if !found {
		t.Errorf("the refusal misses %q\n%s", r.library, refusal)
	}

	return shared
}

func TestEveryLoaderNamesEveryMistakeOfTheSettingsInOneMessage(t *testing.T) {
	t.Parallel()

	const (
		apiKey  = "resolving apiKey: set it with --api-key, DEMO_API_KEY or the config file"
		names   = "resolving names: set it with --names, DEMO_NAMES or the config file"
		path    = "resolving path when store is disk: set it with --path, DEMO_PATH or the config file"
		places  = "resolving places when store is disk: set it with --places, DEMO_PLACES or the config file"
		homeDir = "resolving homeDir: set it with --home-dir or DEMO_HOME"
		output  = "reading output from --output: parsing output hidden: the values are yaml, json"
		withKey = "--api-key=12345678"
	)

	spec := specOf(`
apiKey:
  type: string
  x-secret: true
configDir:
  type: string
  default: "{homeDir}"
configFile:
  type: string
  format: config-file
  default: "{configDir}/config.yaml"
count:
  type: integer
  default: 1
homeDir:
  type: string
  x-env: DEMO_HOME
names:`+listOfTexts+`
output:
  type: string
  enum:
    - yaml
    - json
  default: yaml
path:
  type: string
  default: "{homeDir}/x"
  x-required-when:
    key: store
    equals: disk
places:`+mapOfTexts+`
  default: {}
  x-required-when:
    key: store
    equals: disk
store:
  type: string
  default: memory
url:
  type: string
  default: "{apiKey}x"
  x-secret: true
`) + "      required:\n        - apiKey\n        - homeDir\n        - names\n"

	commands := otherLoaders(t, spec, plainMains)
	commands[configgen.LangRust] = []string{buildCrate(t, demoManifest, emptyMain, emitted(t, configgen.LangRust, spec))}

	for _, test := range []mistakesRun{
		{name: "one missing value", args: []string{"--names=a"}, lines: []string{apiKey}},
		{name: "two missing values", lines: []string{apiKey, names}},
		{name: "a missing value that a choice needs stands last", args: []string{"--store=disk"}, lines: []string{apiKey, names, path, places}},
		{
			name:     "a value that a choice needs has a line although its default names a missing value",
			homeless: true,
			args:     []string{withKey, "--config-dir=@home", "--names=a", "--places=a=b", "--store=disk"},
			lines:    []string{homeDir, path},
		},
		{name: "a wrong choice beside missing values", args: []string{withKey, "--output=xml", "--store=disk"}, lines: []string{names, output, path, places}},
		{name: "the file holds one of two missing values", file: "names:\n  - a\n", lines: []string{apiKey}},
		{name: "a missing path of the file stands alone", homeless: true, lines: []string{homeDir}},
		{name: "a mistake in the file stands alone", file: "nope: a\n", lines: []string{"unknown entry"}, ownWords: true},
		{name: "an unknown flag stands alone", args: []string{"--nope=1"}, lines: []string{"unknown flag"}, ownWords: true},
		{
			name:     "a short secret and a wrong number stay hidden",
			args:     []string{"--api-key=1234567", "--count=many"},
			lines:    []string{"the secret is shorter than 8 characters", "parsing count hidden as int", names},
			ownWords: true,
		},
		{name: "the file is read when only its default path is missing", homeless: true, file: "names:\n  - a\n", args: []string{"--config-file=@home/config.yaml"}, lines: []string{homeDir, apiKey}},
		{name: "the file is read when a value between it and the missing one is given", homeless: true, file: "names:\n  - a\n", args: []string{"--config-dir=@home"}, lines: []string{homeDir, apiKey}},
		{name: "a mistake in the file stands beside the mistakes of its path", homeless: true, file: "nope: a\n", args: []string{"--config-dir=@home"}, lines: []string{homeDir, "unknown entry"}, ownWords: true},
	} {
		t.Run(test.name, func(t *testing.T) { test.check(t, commands) })
	}
}

func TestEveryLoaderNamesTheKeyOfEveryWrongValue(t *testing.T) {
	t.Parallel()

	spec := specOf(`
closeTime:
  type: string
  format: duration
  default: 1s
count:
  type: integer
  default: 1
isLoud:
  type: boolean
  default: false
openTime:
  type: string
  format: duration
  default: 1s
`)

	commands := otherLoaders(t, spec, plainMains)
	golang := map[string][]string{configgen.LangGo: commands[configgen.LangGo]}

	delete(commands, configgen.LangGo)
	commands[configgen.LangRust] = []string{buildCrate(t, emptyManifest, emptyMain, emitted(t, configgen.LangRust, spec))}

	args := []string{"--close-time=5", "--open-time=5", "--is-loud=maybe", "--count=many"}

	mistakesRun{args: args, ownWords: true, lines: []string{
		`parsing closeTime "5" as duration`, `parsing count "many" as int`, `parsing isLoud "maybe" as bool`, `parsing openTime "5" as duration`,
	}}.check(t, golang)

	mistakesRun{args: args, lines: []string{
		`reading closeTime from --close-time: parsing duration "5"`,
		`reading count from --count: parsing count "many" as int`,
		`reading isLoud from --is-loud: parsing bool "maybe"`,
		`reading openTime from --open-time: parsing duration "5"`,
	}}.check(t, commands)
}

func TestEveryLoaderNamesAShortSecretFromADefaultBesideEveryOtherMistake(t *testing.T) {
	t.Parallel()

	const (
		short   = "the secret is shorter than 8 characters, a short text is easy to guess and can stand inside an ordinary word"
		missing = "resolving other: set it with --other or DEMO_OTHER"
	)

	spec := specOf(`
other:
  type: integer
token:
  type: string
  default: "{user}x"
  x-secret: true
user:
  type: string
  default: a
`) + "      required:\n        - other\n"

	commands := otherLoaders(t, spec, plainMains)
	commands[configgen.LangRust] = []string{buildCrate(t, emptyManifest, emptyMain, emitted(t, configgen.LangRust, spec))}

	mistakesRun{lines: []string{missing, "resolving token: " + short}}.check(t, commands)
	mistakesRun{args: []string{"--other=1"}, lines: []string{"resolving token: " + short}}.check(t, commands)
	mistakesRun{args: []string{"--user=1234567"}, lines: []string{missing}}.check(t, commands)
}

type mistakesRun struct {
	name     string
	file     string
	homeless bool
	args     []string
	lines    []string
	ownWords bool
}

func (r mistakesRun) check(t *testing.T, commands map[string][]string) {
	t.Helper()

	directory := t.TempDir()
	home := "DEMO_HOME=" + directory

	if r.homeless {
		home = "NO_HOME="
	}

	if r.file != "" {
		writeFiles(t, directory, map[string]string{"config.yaml": r.file})
	}

	for language, command := range commands {
		answer := demoRun{args: r.args}.answerOf(t, strings.NewReplacer("@home", directory), home, command...)
		lines := strings.Split(strings.TrimSuffix(answer.stderr, "\n"), "\n")

		same := slices.EqualFunc(lines, r.lines, func(line, want string) bool {
			return line == want || r.ownWords && strings.Contains(line, want)
		})
		if !answer.failed || !same {
			t.Errorf("%s prints\n%s\nthe lines are\n%s", language, answer.stderr, strings.Join(r.lines, "\n"))
		}
	}
}
