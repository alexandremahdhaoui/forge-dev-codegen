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

			demoRun{stdout: []string{"{}"}}.check(t, bin, nil)
			demoRun{args: []string{"--nope=1"}, stderr: `checking flag "nope"`}.check(t, bin, nil)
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

			demoRun{stdout: []string{"{}"}}.check(t, bin, nil)
			demoRun{args: []string{"--nope=1"}, stderr: `checking flag "nope"`}.check(t, bin, nil)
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
	name         string
	file         string
	env          []string
	args         []string
	stdout       []string
	stderr       string
	library      string
	othersRefuse string
	ownWords     bool
	rustOnly     bool
}

type answer struct {
	failed bool
	stdout string
	stderr string
}

func (r demoRun) check(t *testing.T, bin string, others map[string][]string) {
	t.Helper()

	home := t.TempDir()
	path := filepath.Join(home, "config.yaml")

	if r.file != "" {
		if err := os.WriteFile(path, []byte(r.file), 0o600); err != nil {
			t.Fatalf("writing the config file: %v", err)
		}
	}

	place := strings.NewReplacer("@home", home, "@file", path)

	rust := r.answerOf(t, place, "DEMO_HOME="+home, bin)

	if rust.failed != (r.stderr != "") {
		t.Fatalf("got %+v", rust)
	}

	for _, want := range r.stdout {
		if !strings.Contains(rust.stdout, place.Replace(want)) {
			t.Errorf("stdout misses %s\n%s", place.Replace(want), rust.stdout)
		}
	}

	if want := place.Replace(r.stderr); !strings.Contains(rust.stderr, want) {
		t.Errorf("stderr misses %s\n%s", want, rust.stderr)
	}

	if r.rustOnly {
		return
	}

	for language, command := range others {
		t.Run(language, func(t *testing.T) {
			other := r.answerOf(t, place, "DEMO_HOME="+home, command...)
			if r.othersRefuse == "" {
				r.checkAgainst(t, rust, other)
			} else if want := place.Replace(r.othersRefuse); !other.failed || !strings.Contains(other.stderr, want) {
				t.Errorf("the refusal misses %s\n%+v", want, other)
			}
		})
	}
}

func (r demoRun) answerOf(t *testing.T, place *strings.Replacer, home string, command ...string) answer {
	t.Helper()

	cmd := exec.Command(command[0], command[1:]...)
	cmd.Env = []string{home, "NODE_NO_WARNINGS=1"}

	for _, entry := range r.env {
		cmd.Env = append(cmd.Env, place.Replace(entry))
	}

	for _, arg := range r.args {
		cmd.Args = append(cmd.Args, place.Replace(arg))
	}

	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	var exit *exec.ExitError
	if err := cmd.Run(); err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		t.Fatalf("running the demo: %v\n%s", err, &stderr)
	}

	return answer{failed: exit != nil, stdout: stdout.String(), stderr: stderr.String()}
}

func TestEveryLoaderReadsEveryKindOfKeyFromEverySource(t *testing.T) {
	t.Parallel()

	spec := specOf(demoSpec) + "      required:\n        - homeDir\n"
	bin := buildCrate(t, demoManifest, demoMain, emitted(t, configgen.LangRust, spec))
	others := otherLoaders(t, spec, plainMains)

	const (
		inFile = `reading config file "@file": `
		atOne  = inFile + "line 1 column 1: "
	)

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
			file: "count: 7\ngreeting: '1.10'\nlabels:\n  a: \"0444\"\noutput: json\nstateDir: /srv\ntags:\n  - 'no'\ntimeout: 2m\ntoken: t\nverbose: true\n",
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
			stderr: `reading config file "@home/other.yaml": No such file or directory`, library: `other.yaml": `,
		},
		{
			name:   "a missing file named by an environment variable is refused",
			env:    []string{"DEMO_CONFIG_FILE=@home/other.yaml"},
			stderr: `reading config file "@home/other.yaml": No such file or directory`, library: `other.yaml": `,
		},
		{
			name:   "a directory in place of the file is refused",
			args:   []string{"--config-file=@home"},
			stderr: `reading config file "@home": Is a directory`, library: `": `,
		},
		{
			name:   "an unknown entry is refused with its line and the known entries",
			file:   "greeting: x\ngreting: y\n",
			stderr: "reading config file \"@file\": line 2 column 1: unknown field `greting`, expected one of `count`, `greeting`, `labels`, `output`, `stateDir`, `tags`, `timeout`, `token`, `verbose`", library: "column 1: ",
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
			stderr: "reading config file \"@file\": line 1 column 9: the value is missing", library: " column",
		},
		{
			name:   "an entry with the word null is refused",
			file:   "count: 1\ngreeting: Null\n",
			stderr: inFile + "line 2 column 11: the value is missing", library: "column 11: ",
		},
		{
			name:   "a quoted null is a text",
			file:   "greeting: 'null'\n",
			stdout: []string{`"greeting":"null"`},
		},
		{
			name:   "a list entry with no value is refused",
			file:   "tags:\n  - a\n  -\n",
			stderr: inFile + "line 3 column 4: the value is missing", library: "column 4: ",
		},
		{
			name:   "a map name with no value is refused",
			file:   "labels:\n  a:\n",
			stderr: inFile + "line 2 column", library: " column",
		},
		{
			name:   "an entry written twice is refused",
			file:   "greeting: a\ngreeting: b\n",
			stderr: inFile + "line 2 column 1: duplicate mapping key `greeting` is not allowed here", library: "column 1: ",
		},
		{
			name:   "a map name written twice in the file is refused",
			file:   "labels:\n  a: b\n  a: c\n",
			stderr: inFile + "line 3 column 3: duplicate mapping key `a` is not allowed here", library: "column 3: ",
		},
		{
			name:   "a list where a text belongs is refused",
			file:   "greeting:\n  - a\n",
			stderr: `reading config file "@file": line 2 column 3: expected string scalar`, library: "column 3: ",
		},
		{
			name:   "a text where a list belongs is refused",
			file:   "tags: a\n",
			stderr: inFile + "line 1 column 7: expected sequence start", library: "column 7: ",
		},
		{
			name:   "a text where a map belongs is refused",
			file:   "labels: a\n",
			stderr: inFile + "line 1 column 9: expected mapping start", library: "column 9: ",
		},
		{
			name:   "a map inside a list is refused",
			file:   "tags:\n  - a: b\n",
			stderr: inFile + "line 2 column 5: expected string scalar", library: "column 5: ",
		},
		{
			name:   "a file that holds a list is refused",
			file:   "- a\n",
			stderr: atOne + "expected mapping start", library: "column 1: ",
		},
		{
			name:   "a file that holds the word null is refused",
			file:   "null\n",
			stderr: atOne + "expected mapping start", library: "column 1: ",
		},
		{
			name:   "a file with two documents is refused",
			file:   "greeting: a\n---\ngreeting: b\n",
			stderr: inFile + "line 3 column 1: only single YAML document expected but multiple found", library: `": `,
		},
		{
			name:   "a file that is no YAML is refused",
			file:   "greeting: \"a\n",
			stderr: inFile + "line 1 column 11: unclosed quote", library: `": `,
		},
		{
			name:   "a file that is not UTF-8 is refused",
			file:   "greeting: a\xff\n",
			stderr: inFile + "stream did not contain valid UTF-8", library: `": `,
		},
		{
			name:   "a control character in the file is refused",
			file:   "greeting: a\x01b\n",
			stderr: inFile, library: `": `,
		},
		{
			name:   "an alias of an unknown anchor is refused",
			file:   "greeting: *a\n",
			stderr: inFile, library: `": `,
		},
		{
			name:   "an alias repeats the value of its anchor",
			file:   "greeting: &a hi\ntags:\n  - *a\n",
			stdout: []string{`"greeting":"hi"`, `"tags":["hi"]`},
		},
		{
			name:   "a text in the file stays as written",
			file:   "greeting: '0x1F'\nlabels:\n  '1': 2001-01-01\n  \"true\": 1:30\n  __proto__: '1e3'\n  é: \"\\u00e9\\n\"\ntags:\n  - 'a,b'\n  - ''\n  - |\n    c\n    d\n",
			stdout: []string{`"greeting":"0x1F"`, `"1":"2001-01-01","__proto__":"1e3","true":"1:30","é":"é\n"`, `"tags":["a,b","","c\nd\n"]`},
		},
		{
			name:   "an unquoted number in the place of a string is refused",
			file:   "greeting: 1.10\n",
			stderr: inFile + `line 1 column 11: expected a string but found 1.10, add quotes: "1.10"`,
		},
		{
			name:   "an unquoted hexadecimal number in the place of a string is refused",
			file:   "greeting: 0x1F\n",
			stderr: inFile + `line 1 column 11: expected a string but found 0x1F, add quotes: "0x1F"`,
		},
		{
			name:   "an unquoted boolean in the place of a string is refused",
			file:   "greeting: True\n",
			stderr: inFile + `line 1 column 11: expected a string but found True, add quotes: "True"`,
		},
		{
			name:   "an unquoted word that older YAML reads as a boolean is refused",
			file:   "tags:\n  - a\n  - no\n",
			stderr: inFile + `line 3 column 5: expected a string but found no, add quotes: "no"`,
		},
		{
			name:   "an unquoted number in the place of a value in a map is refused",
			file:   "labels:\n  a: 0444\n",
			stderr: inFile + `line 2 column 6: expected a string but found 0444, add quotes: "0444"`,
		},
		{
			name:   "an unquoted number in the place of a name in a map is refused",
			file:   "labels:\n  1: a\n",
			stderr: inFile + `line 2 column 3: expected a string but found 1, add quotes: "1"`,
		},
		{
			name:   "an unquoted number in the place of a choice is refused",
			file:   "output: 5\n",
			stderr: inFile + `line 1 column 9: expected a string but found 5, add quotes: "5"`,
		},
		{
			name:   "an unquoted text that only starts like a number stays a string",
			file:   "greeting: 1.2.3\ntags:\n  - 5s\n  - 1:30\n  - 2001-01-01\n  - none\n",
			stdout: []string{`"greeting":"1.2.3"`, `"tags":["5s","1:30","2001-01-01","none"]`},
		},
		{
			name:   "a tilde is an entry with no value",
			file:   "greeting: ~\n",
			stderr: inFile + "line 1 column 11: the value is missing", library: "column 11: ",
		},
		{
			name:   "the text of a merge key is a text in the place of a value",
			file:   "greeting: <<\nlabels:\n  a: <<\n  '<<': b\ntags:\n  - <<\n",
			stdout: []string{`"greeting":"<<"`, `"labels":{"<<":"b","a":"<<"}`, `"tags":["<<"]`},
		},
		{
			name:         "a merge key is refused by every loader but Rust",
			file:         "labels:\n  <<:\n    a: b\n",
			stdout:       []string{`"labels":{"a":"b"}`},
			othersRefuse: inFile + "line 2 column 3: the loader reads no merge key",
		},
		{
			name:         "a merge key beside the entries is refused by every loader but Rust",
			file:         "<<:\n  greeting: a\n",
			stdout:       []string{`"greeting":"a"`},
			othersRefuse: atOne + "the loader reads no merge key",
		},
		{
			name:         "a tag of another type is refused by every loader but Rust",
			file:         "greeting: !!binary aGk=\n",
			stdout:       []string{`"greeting":"hi"`},
			othersRefuse: "the loader reads no YAML tag",
		},
		{
			name:   "the tag of a text makes a text",
			file:   "greeting: !!str null\nlabels:\n  a: !!str\ntags:\n  - ! foo\n  - !!str 1\n",
			stdout: []string{`"greeting":"null"`, `"labels":{"a":""}`, `"tags":["foo","1"]`},
		},
		{
			name:   "the last of two equal flags wins",
			args:   []string{"--greeting=a", "--greeting", "b", "--count=3", "--count=4"},
			stdout: []string{`"count":4,"greeting":"b"`},
		},
		{
			name:   "a boolean flag without a value means true",
			args:   []string{"--verbose", "--count=4"},
			stdout: []string{`"count":4`, `"verbose":true`},
		},
		{
			name:   "a flag of a list without a value is refused",
			args:   []string{"--tags=a", "--tags"},
			stderr: `reading flag "tags": missing value`, ownWords: true,
		},
		{
			name:   "names of a map come sorted by their characters",
			env:    []string{"DEMO_LABELS=\U0001F600=a,\uff5e=b,b=c,B=d,10=e,9=f"},
			stdout: []string{"\"labels\":{\"10\":\"e\",\"9\":\"f\",\"B\":\"d\",\"b\":\"c\",\"\uff5e\":\"b\",\"\U0001F600\":\"a\"}"},
		},
		{
			name:   "a map name without a text and a text with an equals sign are read",
			args:   []string{"--labels=a=", "--labels==b"},
			stdout: []string{`"labels":{"":"b","a":""}`},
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
			stderr: `reading timeout from --timeout: parsing duration "5"`, ownWords: true,
		},
		{
			name:   "a wrong boolean names its key and its variable",
			env:    []string{"DEMO_VERBOSE="},
			stderr: `reading verbose from DEMO_VERBOSE: parsing bool ""`, ownWords: true,
		},
		{
			name:   "a wrong number names its key and its variable",
			env:    []string{"DEMO_COUNT=many"},
			stderr: `reading count from DEMO_COUNT: parsing count "many" as int`, ownWords: true,
		},
		{
			name:   "a text that is not UTF-8 is refused",
			env:    []string{"DEMO_GREETING=a\xff"},
			stderr: "reading greeting from DEMO_GREETING: the value is not valid UTF-8", rustOnly: true,
		},
		{
			name:   "a list that is not UTF-8 is refused",
			env:    []string{"DEMO_TAGS=a\xff"},
			stderr: "reading tags from DEMO_TAGS: the value is not valid UTF-8", rustOnly: true,
		},
		{
			name:   "letter case of a choice is ignored for the letters from a to z only",
			args:   []string{"--output=j\u017fon"},
			stderr: "reading output from --output: parsing output \"j\u017fon\": the values are yaml, json, ExpressionSet",
		},
		{
			name:   "a file entry fulfills a key that waits on a choice",
			file:   "token: t\n",
			args:   []string{"--output=json"},
			stdout: []string{`"output":"json"`, `"token":"t"`},
		},
		{
			name:   "a default follows the flag of the key that it names",
			args:   []string{"--home-dir=/srv"},
			stdout: []string{`"stateDir":"/srv/state"`},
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
			stderr: `checking flag "nope"`, ownWords: true,
		},
	} {
		t.Run(run.name, func(t *testing.T) { run.check(t, bin, others) })
	}
}

func TestEveryLoaderRefusesAMissingListAndAMissingMapOnlyWhileTheKeyIsNeeded(t *testing.T) {
	t.Parallel()

	spec := specOf(`
constructor:
  type: string
names:`+listOfTexts+`
places:`+listOfTexts+`
  default: []
  x-required-when:
    key: store
    equals: disk
sizes:`+mapOfTexts+`
store:
  type: string
  enum:
    - memory
    - disk
    - cloud
  default: memory
toString:
  type: boolean
  default: false
zones:`+mapOfTexts+`
  default: {}
  x-required-when:
    key: store
    equals: cloud
`) + "      required:\n        - names\n        - sizes\n"

	bin := buildCrate(t, emptyManifest, emptyMain, emitted(t, configgen.LangRust, spec))
	others := otherLoaders(t, spec, plainMains)

	for _, run := range []demoRun{
		{name: "a missing required list", args: []string{"--sizes=a=b"}, stderr: "resolving names: set it with --names or DEMO_NAMES", library: "names"},
		{name: "a missing required map", args: []string{"--names=a"}, stderr: "resolving sizes: set it with --sizes or DEMO_SIZES", library: "sizes"},
		{
			name:   "waiting keys that nobody needs",
			args:   []string{"--names=a", "--sizes=a=b"},
			stdout: []string{`"names":["a"],"places":[],"sizes":{"a":"b"},"store":"memory"`, `"zones":{}`},
		},
		{
			name:   "a missing waiting list that the choice needs",
			args:   []string{"--names=a", "--sizes=a=b", "--store=DISK"},
			stderr: "resolving places when store is disk: set it with --places or DEMO_PLACES",
		},
		{
			name:   "a missing waiting map that the choice needs",
			args:   []string{"--names=a", "--sizes=a=b", "--store=cloud"},
			stderr: "resolving zones when store is cloud: set it with --zones or DEMO_ZONES",
		},
		{
			name:   "waiting keys that the choice needs",
			env:    []string{"DEMO_PLACES=c", "DEMO_ZONES=d=e"},
			args:   []string{"--names=a", "--sizes=a=b", "--store=cloud"},
			stdout: []string{`"places":["c"]`, `"zones":{"d":"e"}`},
		},
		{
			name:   "flags with the names that every object of TypeScript inherits",
			args:   []string{"--names=a", "--sizes=a=b", "--constructor=c", "--to-string"},
			stdout: []string{`"constructor":"c"`, `"toString":true`},
		},
		{
			name:   "keys with the names that every object of TypeScript inherits and without a value",
			args:   []string{"--names=a", "--sizes=constructor=b"},
			stdout: []string{`"constructor":""`, `"sizes":{"constructor":"b"}`, `"toString":false`},
		},
	} {
		t.Run(run.name, func(t *testing.T) { run.check(t, bin, others) })
	}
}

func TestEveryLoaderReadsAListOfObjectsFromTheConfigFileOnly(t *testing.T) {
	t.Parallel()

	const (
		optional     = "\n      label:\n        type: string"
		repositories = "configFile:\n  type: string\n  format: config-file\n  x-env: DEMO_FILE\nrepositories:" + listOfRepositories + optional
		required     = "      required:\n        - configFile\n        - repositories\n"
		inFile       = `reading config file "@file": `
		complete     = "  - namespace: a\n    address: b\n"
	)

	spec := specOf(repositories) + required
	bin := buildCrate(t, demoManifest, emptyMain, emitted(t, configgen.LangRust, spec))
	others := otherLoaders(t, spec, plainMains)

	for _, run := range []demoRun{
		{
			name:   "two entries in the order of the file",
			file:   "repositories:\n  - namespace: b\n    address: \"x\\\"y\"\n  - address: \"1.10\"\n    namespace: a\n",
			stdout: []string{`"repositories":[{"address":"x\"y","namespace":"b"},{"address":"1.10","namespace":"a"}]`},
		},
		{name: "an unquoted number", file: "repositories:\n  - namespace: 5\n    address: b\n", stderr: inFile + `line 2 column 16: expected a string but found 5, add quotes: "5"`},
		{name: "an empty list", file: "repositories: []\n", stdout: []string{`"repositories":[]`}},
		{name: "a file without the required list", file: "# empty\n", stderr: "resolving repositories: set it with the config file", library: "repositories"},
		{name: "an unknown key", file: "repositories:\n" + complete + "    adress: c\n", stderr: inFile + "line 4 column 5: unknown field `adress`", library: "column 5: "},
		{
			name:   "an optional key in one of two entries",
			file:   "repositories:\n" + complete + "    label: c\n" + complete,
			stdout: []string{`"repositories":[{"address":"b","label":"c","namespace":"a"},{"address":"b","namespace":"a"}]`},
		},
		{
			name:   "an empty text for an optional key",
			file:   "repositories:\n" + complete + "    label: \"\"\n",
			stdout: []string{`"repositories":[{"address":"b","label":"","namespace":"a"}]`},
		},
		{name: "an optional key without a value", file: "repositories:\n" + complete + "    label:\n", stderr: inFile + "line 4 column", library: " column"},
		{name: "an unquoted number for an optional key", file: "repositories:\n" + complete + "    label: 5\n", stderr: inFile + `line 4 column 12: expected a string but found 5, add quotes: "5"`},
		{name: "a missing key", file: "repositories:\n  - namespace: a\n", stderr: "missing field `address`", library: `": `},
		{name: "a key without a value", file: "repositories:\n  - namespace: a\n    address:\n", stderr: inFile + "line 3 column", library: " column"},
		{name: "a key written twice", file: "repositories:\n" + complete + "    address: c\n", stderr: inFile + "line 4 column 5: duplicate", library: "column 5: "},
		{name: "a text in place of the list", file: "repositories: a\n", stderr: inFile + "line 1 column 15: ", library: "column 15: "},
		{name: "a text in place of an entry", file: "repositories:\n  - a\n", stderr: inFile + "line 2 column 5: ", library: "column 5: "},
		{name: "a flag", args: []string{"--repositories=a"}, stderr: `checking flag "repositories"`, ownWords: true},
	} {
		t.Run(run.name, func(t *testing.T) {
			run.env = []string{"DEMO_FILE=@file"}
			run.check(t, bin, others)
		})
	}

	for _, spelling := range strings.Fields(`
		0 -0 +7 007 -007 08 0_1 00_1 -0_1 10_0 1_000 1_0_0 1__0 1_ _1 -_1 0x1F 0X1F -0x1f 0x 0xg 0x1_f 0x_1 0o17 0O17 0o8 0b101 0B1 0b2
		1.5 1. .5 -.5 +.5 . 1.5.2 1e3 1E3 1e+3 1e-3 1e 1e3.5 .5e3 1.e3 1_0.5 1.5_0 1e1_0 1e999 -1e999 0x1p3
		.inf -.inf +.INF .Inf .iNf .nan .NaN .NAN .nAn -.nan +.nan inf nan Infinity NaN
		true True tRuE FALSE yes Yes no NO y Y n N on ON off oFF t f nope 1:30 2001-01-01 1,000 +1-2 5s ٣ 1٣ ſ offſ
		340282366920938463463374607431768211456 0xffffffffffffffffffffffffffffffff 170141183460469231731687303715884105728
	`) {
		t.Run("every language answers the same for "+spelling, func(t *testing.T) {
			run := demoRun{env: []string{"DEMO_FILE=@file"}}
			path := filepath.Join(t.TempDir(), "config.yaml")
			place := strings.NewReplacer("@file", path)

			if err := os.WriteFile(path, []byte("repositories:\n  - namespace: "+spelling+"\n    address: b\n"), 0o600); err != nil {
				t.Fatalf("writing the config file: %v", err)
			}

			rust := run.answerOf(t, place, "DEMO_HOME=/", bin)
			for language, command := range others {
				if other := run.answerOf(t, place, "DEMO_HOME=/", command...); other != rust {
					t.Errorf("the answers differ\nrust %+v\n%s %+v", rust, language, other)
				}
			}
		})
	}
}

func TestClippyAcceptsALoaderWhoseOnlyKeyIsASecret(t *testing.T) {
	t.Parallel()

	const spec = "\npassword:\n  type: string\n  x-secret: true\n"

	bin := buildCrate(t, emptyManifest, emptyMain, emitted(t, configgen.LangRust, specOf(spec)))

	demoRun{args: []string{"--password=12345678"}, stdout: []string{`{"password":"hidden"}`}}.check(t, bin, nil)
}

func TestEveryLoaderRefusesAnEmptySecretOnlyWhileTheKeyIsNeeded(t *testing.T) {
	t.Parallel()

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

	const required = "      required:\n        - always\n"

	bin := buildCrate(t, emptyManifest, emptyMain, emitted(t, configgen.LangRust, specOf(spec)+required))
	others := otherLoaders(t, specOf(spec)+required, plainMains)

	for _, run := range []demoRun{
		{name: "a missing secret", stderr: "resolving always", library: "always"},
		{name: "an empty environment variable", env: []string{"DEMO_ALWAYS="}, stderr: "reading always from DEMO_ALWAYS: the value is empty", ownWords: true},
		{name: "an empty flag", args: []string{"--always="}, stderr: "reading always from --always: the value is empty", ownWords: true},
		{name: "an empty text that is no secret", args: []string{"--always=12345678", "--note="}, stdout: []string{`"note":""`}},
		{name: "an empty waiting secret that nobody needs", args: []string{"--always=12345678", "--waiting="}, stdout: []string{`"waiting":"hidden"`}},
		{
			name:   "a short waiting secret that nobody needs",
			args:   []string{"--always=12345678", "--waiting=b"},
			stderr: "reading waiting from --waiting: the secret is shorter than 8 characters", ownWords: true,
		},
		{
			name:   "a missing waiting secret that the choice needs",
			args:   []string{"--always=12345678", "--store=vault"},
			stderr: "resolving waiting when store is vault: set it with --waiting or DEMO_WAITING",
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
		t.Run(run.name, func(t *testing.T) { run.check(t, bin, others) })
	}
}
