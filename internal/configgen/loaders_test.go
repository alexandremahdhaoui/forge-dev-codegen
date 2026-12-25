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
		for _, named := range []error{ErrMissingRequired, ErrUnknownFlag} {
			if errors.Is(err, named) {
				text = strings.TrimSuffix(text, ": "+named.Error())
			}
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

	line, _, _ := strings.Cut(refusal, "\n")
	if r.library == "" {
		return line
	}

	shared, _, found := strings.Cut(line, r.library)
	if !found {
		t.Errorf("the refusal misses %q\n%s", r.library, line)
	}

	return shared
}
