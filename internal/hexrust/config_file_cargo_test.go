// Copyright 2024 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
package hexrust_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/hexrust"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

func TestEveryProgramHasAConfigFileAndOneLineChoosesAnotherPath(t *testing.T) {
	for name, test := range map[string]struct{ settings, path string }{
		"no line":                      {"", "{homeDir}/.config/stores/config.yaml"},
		"another path":                 {"settings:\n  configFile:\n    default: \"{homeDir}/other.yaml\"\n", "{homeDir}/other.yaml"},
		"another name of the home":     {"settings:\n  home:\n    type: string\n    format: directory\n    x-env: HOME\n    description: Home\n", "{home}/.config/stores/config.yaml"},
		"a path outside of every home": {"settings:\n  configFile:\n    default: /etc/stores.yaml\n", "/etc/stores.yaml"},
	} {
		t.Run(name, func(t *testing.T) {
			root := copyOf(t, stores)
			change(t, root, "controllers.yaml", "types:\n", test.settings+"types:\n")

			files, err := generate(t, root, "driver/idle")
			if err != nil {
				t.Fatalf("generating: %v", err)
			}

			program, err := configgen.FromOpenAPI([]byte(files[hexrust.ConfigSpecFile]), "stores")
			if err != nil {
				t.Fatalf("reading the config spec: %v", err)
			}

			for _, key := range program.Config {
				if key.ConfigFile && (key.Env != "STORES_CONFIG_FILE" || key.Flag != "config-file" || key.Default != test.path) {
					t.Errorf("the key of the config file is %+v, want the path %s", key, test.path)
				}

				if (key.ConfigFile || key.Env == "HOME") && !key.General {
					t.Errorf("a program without a home directory cannot start, because %s is %+v", key.Name, key)
				}
			}

			if !strings.Contains(files[hexrust.ConfigSpecFile], "format: config-file") {
				t.Error("the program has no config file")
			}
		})
	}
}

func TestAProgramReadsItsConfigFileAndStartsWithoutAHomeDirectory(t *testing.T) {
	t.Parallel()

	root := copyOf(t, stores)
	generateInto(t, root, "driver/idle")

	if out, err := cargo(t, root, "build"); err != nil {
		t.Fatalf("cargo build: %v\n%s", err, out)
	}

	empty, filled := t.TempDir(), t.TempDir()
	writeUnder(t, filled)(".config/stores/config.yaml", "colour: red\n")

	t.Run("a file below the root directory is never the usual file", func(t *testing.T) {
		run := exec.Command("bwrap", "--unshare-all", "--die-with-parent", "--clearenv",
			"--ro-bind", "/usr", "/usr", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64",
			"--ro-bind", builtBinary(root, "stores"), "/program",
			"--ro-bind", filepath.Join(filled, ".config"), "/.config", "/program")

		if out, err := run.CombinedOutput(); err != nil {
			t.Errorf("a program without a home directory reads /.config/stores/config.yaml: %v\n%s", err, out)
		}
	})

	for name, test := range map[string]struct {
		environment, words []string
		want               string
	}{
		"no file at the usual path":            {environment: []string{"HOME=" + empty}},
		"no home directory":                    {environment: []string{}},
		"an unknown entry at the usual path":   {environment: []string{"HOME=" + filled}, want: "config.yaml"},
		"a missing file that a flag names":     {environment: []string{"HOME=" + empty}, words: []string{"--config-file=/missing.yaml"}, want: `reading config file "/missing.yaml": No such file or directory`},
		"a missing file that a variable names": {environment: []string{"STORES_CONFIG_FILE=/missing.yaml"}, want: `reading config file "/missing.yaml": No such file or directory`},
	} {
		t.Run(name, func(t *testing.T) {
			run := exec.Command(builtBinary(root, "stores"), test.words...)
			run.Env = test.environment

			out, err := run.CombinedOutput()
			if (err == nil) != (test.want == "") || !strings.Contains(string(out), test.want) {
				t.Errorf("the program ends with %v and prints %q, want %q", err, out, test.want)
			}
		})
	}
}

func TestAProgramWithoutACrateOfItsMainIsRefusedByName(t *testing.T) {
	for _, name := range []string{"anyhow", "tokio"} {
		root := copyOfTheProgram(t)
		change(t, root, "Cargo.toml", "\n"+name+" = ", "\nother = ")

		_, err := generate(t, root, cellsOfTheProgram...)
		if err == nil || !strings.Contains(err.Error(), "main needs the crates anyhow, tokio, and ") || !strings.Contains(err.Error(), "names no "+name) {
			t.Errorf("without %s: got %v", name, err)
		}
	}
}

func TestAToolWithAStoreAndWithoutAServerNeedsTokio(t *testing.T) {
	root := copyOfTheTool(t)
	change(t, root, "wiring.yaml", "ports:\n  Observability:\n    default: observability_directory\n    adapters:\n      observability_collector:\n        adapterPolicy:\n          defaultOperation:\n            timeLimit: 5s\n", "")
	change(t, root, "wiring.yaml", "drivers:\n  rest:\n    enabled: true\n    limits:\n      openRequests: 256\n      requestTimeLimit: 30s\n", "")
	change(t, root, "forge-dev.yaml", "    - driver/rest\n", "")
	change(t, root, "controllers.yaml", "  Memo:\n    ports:\n      - MemoStore\n    methods:\n      create:\n        input: Memo\n        answer: Memo\n", "")

	files, err := programtest.GenerateRoot(t, root)
	if err != nil {
		t.Fatal(err)
	}

	if main := files[mainOfTheTool]; !strings.Contains(main, "MemoSqlite") || strings.Contains(main, "run_serve") {
		t.Fatalf("the tool needs a store and no server\n%s", main)
	}

	change(t, root, "Cargo.toml", "\ntokio = ", "\nother = ")

	_, err = programtest.GenerateRoot(t, root)
	if err == nil || !strings.Contains(err.Error(), "main needs the crates anyhow, tokio, and ") || !strings.Contains(err.Error(), "names no tokio") {
		t.Errorf("without tokio: got %v", err)
	}
}

func TestAProgramWithoutTheCratesOfItsConfigFileIsRefusedByName(t *testing.T) {
	root := copyOf(t, stores)
	change(t, root, "Cargo.toml", "serde-saphyr = ", "other = ")

	if _, err := generate(t, root, "driver/idle"); err == nil || !strings.Contains(err.Error(), "the config file of the program") || !strings.Contains(err.Error(), "serde-saphyr") {
		t.Errorf("got %v", err)
	}
}
