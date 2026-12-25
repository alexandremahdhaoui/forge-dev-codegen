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
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/cargotest"
	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
)

const demoSpec = `
configFile:
  type: string
  format: config-file
  default: "{homeDir}/config.yaml"
count:
  type: integer
  default: 2
greeting:
  type: string
  default: hello
homeDir:
  type: string
  x-env: DEMO_HOME
labels:
  type: object
  additionalProperties:
    type: string
  default:
    team: core
output:
  type: string
  enum:
    - yaml
    - json
    - ExpressionSet
  default: yaml
stateDir:
  type: string
  default: "{homeDir}/state"
tags:
  type: array
  items:
    type: string
  default:
    - one
    - two
timeout:
  type: string
  format: duration
  default: 5s
token:
  type: string
  x-required-when:
    key: output
    equals: json
verbose:
  type: boolean
  default: false
`

const demoManifest = `[workspace]

[package]
name = "demo"
version = "0.1.0"
edition = "2021"

[dependencies]
serde = { version = "1", features = ["derive"] }
serde-saphyr = "3.1"

[lints.clippy]
disallowed_methods = "deny"
disallowed_types = "deny"
`

const demoClippy = `disallowed-methods = ["std::fs::read_to_string", "std::fs::write"]
disallowed-types = ["std::fs::File"]
`

const demoMain = `mod config;

use config::{DemoConfig, OutputChoice};

fn main() {
    let args: Vec<String> = std::env::args().skip(1).collect();

    match DemoConfig::load(&args) {
        Ok(config) => {
            let home: &str = &config.home_dir;
            let tags: &Vec<String> = &config.tags;
            let team: Option<&String> = config.labels.get("team");
            assert!(!home.is_empty() && tags.len() < 9 && team.is_none_or(|t| !t.is_empty()));
            assert_eq!(config.output == OutputChoice::Yaml, config.output.as_str() == "yaml");
            println!("{}", config.json());
        }
        Err(error) => {
            eprintln!("{error}");
            std::process::exit(1);
        }
    }
}
`

const emptyManifest = `[workspace]

[package]
name = "demo"
version = "0.1.0"
edition = "2021"
`

const emptyMain = `mod config;

fn main() {
    let args: Vec<String> = std::env::args().skip(1).collect();

    match config::DemoConfig::load(&args) {
        Ok(config) => println!("{}", config.json()),
        Err(error) => {
            eprintln!("{error}");
            std::process::exit(1);
        }
    }
}
`

const emptyGoMain = `package main

import (
	"fmt"
	"os"
)

func main() {
	config, err := LoadDemoConfig(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	text, err := config.JSON()
	fmt.Println(text, err)
}
`

func TestASpecWithNoKeyGivesALoaderThatStillRefusesAnUnknownFlag(t *testing.T) {
	t.Parallel()

	for name, spec := range map[string]string{
		"no properties":    "components:\n  schemas:\n    Spec:\n      type: object\n",
		"empty properties": "components:\n  schemas:\n    Spec:\n      type: object\n      properties: {}\n",
	} {
		t.Run(name+" in Rust", func(t *testing.T) {
			bin := buildCrate(t, emptyManifest, emptyMain, emitted(t, configgen.LangRust, spec))

			demoRun{stdout: []string{"{}"}}.check(t, bin)
			demoRun{args: []string{"--nope=1"}, stderr: `checking flag "nope"`}.check(t, bin)
		})

		t.Run(name+" in Go", func(t *testing.T) {
			root := t.TempDir()
			bin := filepath.Join(root, "demo")

			writeFiles(t, root, map[string]string{
				"go.mod":    "module demo\n\ngo 1.24\n",
				"main.go":   emptyGoMain,
				"config.go": strings.Replace(emitted(t, configgen.LangGo, spec), "\npackage config\n", "\npackage main\n", 1),
			})
			run(t, root, []string{"GOWORK=off"}, "go", "build", "-o", bin, ".")

			demoRun{stdout: []string{"{}"}}.check(t, bin)
			demoRun{args: []string{"--nope=1"}, stderr: `checking flag "nope"`}.check(t, bin)
		})
	}
}

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()

	for path, content := range files {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("making the directory of %s: %v", path, err)
		}

		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatalf("writing %s: %v", path, err)
		}
	}
}

func run(t *testing.T, dir string, env []string, name string, args ...string) {
	t.Helper()

	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
}

func buildDemo(t *testing.T) string {
	t.Helper()

	return buildCrate(t, demoManifest, demoMain,
		emitted(t, configgen.LangRust, specOf(demoSpec)+"      required:\n        - homeDir\n"))
}

func buildCrate(t *testing.T, manifest, main, config string) string {
	t.Helper()

	root := t.TempDir()

	writeFiles(t, root, map[string]string{
		"Cargo.toml":    manifest,
		"clippy.toml":   demoClippy,
		"src/main.rs":   main,
		"src/config.rs": config,
	})

	cargotest.ShareLibraries(t, root, "clippy")
	run(t, root, nil, "cargo", "clippy", "--all-targets", "--", "-D", "warnings")

	cargotest.ShareLibraries(t, root, "build")
	run(t, root, nil, "cargo", "build")

	return filepath.Join(root, "target", "debug", "demo")
}

type demoRun struct {
	name   string
	file   string
	env    []string
	args   []string
	stdout []string
	stderr string
}

func (r demoRun) check(t *testing.T, bin string) {
	t.Helper()

	home := t.TempDir()
	path := filepath.Join(home, "config.yaml")

	if r.file != "" {
		if err := os.WriteFile(path, []byte(r.file), 0o600); err != nil {
			t.Fatalf("writing the config file: %v", err)
		}
	}

	place := strings.NewReplacer("@home", home, "@file", path)

	cmd := exec.Command(bin)
	cmd.Env = []string{"DEMO_HOME=" + home}

	for _, entry := range r.env {
		cmd.Env = append(cmd.Env, place.Replace(entry))
	}

	for _, arg := range r.args {
		cmd.Args = append(cmd.Args, place.Replace(arg))
	}

	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	var exit *exec.ExitError
	if err := cmd.Run(); err != nil && !errors.As(err, &exit) {
		t.Fatalf("running the demo: %v", err)
	}

	if failed := cmd.ProcessState.ExitCode() != 0; failed != (r.stderr != "") {
		t.Fatalf("got exit %d\nstdout %s\nstderr %s", cmd.ProcessState.ExitCode(), &stdout, &stderr)
	}

	for _, want := range r.stdout {
		if !strings.Contains(stdout.String(), place.Replace(want)) {
			t.Errorf("stdout misses %s\n%s", place.Replace(want), &stdout)
		}
	}

	if want := place.Replace(r.stderr); !strings.Contains(stderr.String(), want) {
		t.Errorf("stderr misses %s\n%s", want, &stderr)
	}
}

func TestTheRustLoaderReadsEveryKindOfKeyFromEverySource(t *testing.T) {
	t.Parallel()

	bin := buildDemo(t)

	for _, run := range []demoRun{
		{
			name: "a missing file at the default path leaves every default",
			stdout: []string{
				`{"configFile":"@file","count":2,"greeting":"hello","homeDir":"@home","labels":{"team":"core"},` +
					`"output":"yaml","stateDir":"@home/state","tags":["one","two"],"timeout":5000,"token":"","verbose":false}`,
			},
		},
		{
			name: "a file entry wins over the default",
			file: "count: 7\ngreeting: 1.10\nlabels:\n  a: 0444\noutput: json\nstateDir: /srv\ntags:\n  - no\ntimeout: 2m\ntoken: t\nverbose: true\n",
			stdout: []string{
				`"count":7,"greeting":"1.10"`, `"labels":{"a":"0444"},"output":"json","stateDir":"/srv","tags":["no"],"timeout":120000,"token":"t","verbose":true`,
			},
		},
		{
			name:   "an environment variable wins over the file",
			file:   "count: 7\ngreeting: file\nlabels:\n  a: file\noutput: json\ntags:\n  - file\n",
			env:    []string{"DEMO_COUNT=8", "DEMO_GREETING=env", "DEMO_LABELS=b=env,c=x=y", "DEMO_OUTPUT=yaml", "DEMO_TAGS=env,more"},
			stdout: []string{`"count":8,"greeting":"env"`, `"labels":{"b":"env","c":"x=y"},"output":"yaml"`, `"tags":["env","more"]`},
		},
		{
			name: "a flag wins over the environment variable",
			file: "count: 7\ngreeting: file\nlabels:\n  a: file\noutput: json\ntags:\n  - file\n",
			env:  []string{"DEMO_COUNT=8", "DEMO_GREETING=env", "DEMO_LABELS=b=env", "DEMO_OUTPUT=json", "DEMO_TAGS=env"},
			args: []string{
				"--count", "9", "--greeting=flag", "--labels", "c=flag", "--labels=d=flag", "--output", "expressionset",
				"--tags", "a,b", "--tags=c",
			},
			stdout: []string{`"count":9,"greeting":"flag"`, `"labels":{"c":"flag","d":"flag"},"output":"ExpressionSet"`, `"tags":["a,b","c"]`},
		},
		{
			name:   "an empty environment variable empties a list and a map",
			env:    []string{"DEMO_LABELS=", "DEMO_TAGS="},
			stdout: []string{`"labels":{}`, `"tags":[]`},
		},
		{
			name:   "an empty list and an empty map in the file replace the default",
			file:   "labels: {}\ntags: []\n",
			stdout: []string{`"labels":{}`, `"tags":[]`},
		},
		{
			name:   "a file that holds only a comment sets nothing",
			file:   "# nothing\n",
			stdout: []string{`"greeting":"hello"`},
		},
		{
			name:   "an empty path reads no file",
			file:   "greeting: file\n",
			args:   []string{"--config-file="},
			stdout: []string{`"greeting":"hello"`},
		},
		{
			name:   "a named file that is missing is refused",
			args:   []string{"--config-file=@home/other.yaml"},
			stderr: `reading config file "@home/other.yaml": No such file or directory`,
		},
		{
			name:   "a missing file named by an environment variable is refused",
			env:    []string{"DEMO_CONFIG_FILE=@home/other.yaml"},
			stderr: `reading config file "@home/other.yaml": No such file or directory`,
		},
		{
			name:   "an unknown entry is refused with its line and the known entries",
			file:   "greeting: x\ngreting: y\n",
			stderr: "reading config file \"@file\": line 2 column 1: unknown field `greting`, expected one of `count`, `greeting`, `labels`, `output`, `stateDir`, `tags`, `timeout`, `token`, `verbose`",
		},
		{
			name:   "an entry for a key that the default path reads is refused",
			file:   "greeting: x\nhomeDir: /srv\n",
			stderr: `reading config file "@file": entry "homeDir": the path of this file depends on it, set it with --home-dir or DEMO_HOME`,
		},
		{
			name:   "an entry for the path of the file itself is refused",
			file:   "configFile: /srv\n",
			stderr: `reading config file "@file": entry "configFile": the path of this file depends on it, set it with --config-file or DEMO_CONFIG_FILE`,
		},
		{
			name:   "an entry with no value is refused",
			file:   "greeting:\n",
			stderr: "reading config file \"@file\": line 1 column 9: cannot deserialize null into string",
		},
		{
			name:   "an entry written twice is refused",
			file:   "greeting: a\ngreeting: b\n",
			stderr: `reading config file "@file": line 2 column 1: duplicate mapping key: greeting`,
		},
		{
			name:   "a list where a text belongs is refused",
			file:   "greeting:\n  - a\n",
			stderr: `reading config file "@file": line 2 column 3: expected string scalar`,
		},
		{
			name:   "a wrong number in the file is refused even when a flag wins",
			file:   "count: many\n",
			args:   []string{"--count=3"},
			stderr: `reading config file "@file": entry "count": parsing "many" as int`,
		},
		{
			name:   "a wrong boolean in the file is refused",
			file:   "verbose: yes\n",
			stderr: `reading config file "@file": entry "verbose": parsing bool "yes"`,
		},
		{
			name:   "a wrong duration in the file is refused",
			file:   "timeout: 5\n",
			stderr: `reading config file "@file": entry "timeout": parsing duration "5"`,
		},
		{
			name:   "a wrong choice in the file is refused",
			file:   "output: xml\n",
			stderr: `reading config file "@file": entry "output": parsing output "xml": the values are yaml, json, ExpressionSet`,
		},
		{
			name:   "a wrong choice in a flag is refused",
			args:   []string{"--output=xml"},
			stderr: `parsing output "xml": the values are yaml, json, ExpressionSet`,
		},
		{
			name:   "a map entry with no name is refused",
			args:   []string{"--labels=core"},
			stderr: `parsing labels "core": an entry is written as name=value`,
		},
		{
			name:   "a map name written twice is refused",
			env:    []string{"DEMO_LABELS=a=1,a=2"},
			stderr: `parsing labels "a=2": the name "a" appears twice`,
		},
		{
			name:   "an empty entry between two commas is refused",
			env:    []string{"DEMO_TAGS=a,,b"},
			stderr: `parsing tags "a,,b": an entry between two commas is empty`,
		},
		{
			name:   "an empty flag empties a list and a map",
			args:   []string{"--labels=", "--tags="},
			stdout: []string{`"labels":{}`, `"tags":[]`},
		},
		{
			name:   "an empty flag beside another flag of the same list is refused",
			args:   []string{"--tags=a", "--tags="},
			stderr: `reading tags from --tags: parsing tags "a,": an entry of a repeated flag is empty`,
		},
		{
			name:   "a wrong duration names its key and its flag",
			args:   []string{"--timeout=5"},
			env:    []string{"DEMO_TIMEOUT=5s"},
			stderr: `reading timeout from --timeout: parsing duration "5"`,
		},
		{
			name:   "a wrong boolean names its key and its variable",
			env:    []string{"DEMO_VERBOSE="},
			stderr: `reading verbose from DEMO_VERBOSE: parsing bool ""`,
		},
		{
			name:   "a wrong number names its key and its variable",
			env:    []string{"DEMO_COUNT=many"},
			stderr: `reading count from DEMO_COUNT: parsing count "many" as int`,
		},
		{
			name:   "a text that is not UTF-8 is refused",
			env:    []string{"DEMO_GREETING=a\xff"},
			stderr: "reading greeting from DEMO_GREETING: the value is not UTF-8 text",
		},
		{
			name:   "a list that is not UTF-8 is refused",
			env:    []string{"DEMO_TAGS=a\xff"},
			stderr: "reading tags from DEMO_TAGS: the value is not UTF-8 text",
		},
		{
			name:   "a required key with no value is refused",
			args:   []string{"--config-file="},
			env:    []string{"DEMO_OUTPUT=JSON"},
			stderr: "resolving token when output is json: set it with --token, DEMO_TOKEN or the config file",
		},
		{
			name:   "an unknown flag is refused",
			args:   []string{"--nope=1"},
			stderr: `checking flag "nope"`,
		},
	} {
		t.Run(run.name, func(t *testing.T) { run.check(t, bin) })
	}
}

func TestTheRustLoaderRefusesAnEmptySecretOnlyWhileTheKeyIsNeeded(t *testing.T) {
	const spec = `
always:
  type: string
  x-secret: true
note:
  type: string
store:
  type: string
  default: memory
waiting:
  type: string
  x-secret: true
  x-required-when:
    key: store
    equals: vault
`

	bin := buildCrate(t, emptyManifest, emptyMain, emitted(t, configgen.LangRust, specOf(spec)+"      required:\n        - always\n"))

	for _, run := range []demoRun{
		{name: "a missing secret", stderr: "resolving always"},
		{name: "an empty environment variable", env: []string{"DEMO_ALWAYS="}, stderr: "reading always from DEMO_ALWAYS: the value is empty"},
		{name: "an empty flag", args: []string{"--always="}, stderr: "reading always from --always: the value is empty"},
		{name: "an empty text that is no secret", args: []string{"--always=12345678", "--note="}, stdout: []string{`"note":""`}},
		{name: "an empty waiting secret that nobody needs", args: []string{"--always=12345678", "--waiting="}, stdout: []string{`"waiting":"hidden"`}},
		{
			name:   "a short waiting secret that nobody needs",
			args:   []string{"--always=12345678", "--waiting=b"},
			stderr: "reading waiting from --waiting: the secret is shorter than 8 characters",
		},
		{
			name:   "an empty waiting secret that the choice needs",
			args:   []string{"--always=12345678", "--store=vault", "--waiting="},
			stderr: "resolving waiting when store is vault: the secret is empty",
		},
		{
			name:   "a waiting secret that the choice needs",
			args:   []string{"--always=12345678", "--store=vault", "--waiting=87654321"},
			stdout: []string{`"waiting":"hidden"`},
		},
	} {
		t.Run(run.name, func(t *testing.T) { run.check(t, bin) })
	}
}
