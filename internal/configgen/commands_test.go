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
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
)

const commandProperties = `
configFile:
  type: string
  format: config-file
  minLength: 1
  default: "{homeDir}/config.yaml"
  x-general: true
greeting:
  type: string
  x-commands:
    - write
  x-argument-of:
    - write
homeDir:
  type: string
  minLength: 1
  x-env: DEMO_HOME
  x-general: true
memoDir:
  type: string
  default: "{homeDir}/memos"
  x-commands:
    - write
  x-general: true
mode:
  type: string
  enum:
    - fast
    - slow
  default: fast
  x-commands:
    - write
    - read-all
retries:
  type: integer
  default: 1
  x-commands:
    - write
  x-general: true
type:
  type: string
  default: plain
  x-commands:
    - read-all
`

const commandSpec = `      x-commands:
        - write
        - read-all
      required:
        - greeting
        - homeDir
`

const commandMain = `mod config;

fn main() {
    let args: Vec<String> = std::env::args().skip(1).collect();

    let shown = match args[0].as_str() {
        "write" => config::DemoWriteConfig::load(&args[1..]).map(|config| config.json()),
        _ => config::DemoReadAllConfig::load(&args[1..]).map(|config| [config.json(), config.r#type].concat()),
    };

    match shown {
        Ok(json) => println!("{json}"),
        Err(error) => {
            eprintln!("{error}");
            std::process::exit(1);
        }
    }
}
`

const commandGoMain = `package main

import (
	"fmt"
	"os"
)

func main() {
	shown, err := show(os.Args[1], os.Args[2:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	fmt.Println(shown)
}

func show(command string, args []string) (string, error) {
	if command == "write" {
		config, err := LoadDemoWriteConfig(args)
		if err != nil {
			return "", err
		}

		return config.JSON()
	}

	config, err := LoadDemoReadAllConfig(args)
	if err != nil {
		return "", err
	}

	text, err := config.JSON()

	return text + config.Type, err
}
`

func TestEveryRustCommandLoadsOnlyTheKeysThatItUses(t *testing.T) {
	t.Parallel()

	bin := buildCrate(t, demoManifest, commandMain, emitted(t, configgen.LangRust, specOf(commandProperties)+commandSpec))

	checkCommands(t, bin, `reading retries from --retries: parsing retries "b" as int`, "No such file or directory")
}

func TestEveryGoCommandLoadsOnlyTheKeysThatItUses(t *testing.T) {
	t.Parallel()

	bin := buildGoProgram(t, commandGoMain, specOf(commandProperties)+commandSpec)

	checkCommands(t, bin, `parsing retries "b" as int`, "no such file or directory")
}

func buildGoProgram(t *testing.T, main, spec string) string {
	t.Helper()

	root := t.TempDir()
	bin := filepath.Join(root, "demo")

	writeFiles(t, root, map[string]string{
		"go.mod":    loaderGoModule,
		"go.sum":    loaderGoSums,
		"main.go":   main,
		"config.go": strings.Replace(emitted(t, configgen.LangGo, spec), "\npackage config\n", "\npackage main\n", 1),
	})
	run(t, root, []string{"GOWORK=off"}, "go", "vet", ".")
	run(t, root, []string{"GOWORK=off"}, "go", "build", "-o", bin, ".")

	return bin
}

func checkCommands(t *testing.T, bin, wrongNumber, missingFile string) {
	t.Helper()

	for _, run := range []secretRun{
		{name: "a command needs its own required key", args: []string{"write"}, want: "resolving greeting: set it with the argument greeting, DEMO_GREETING or the config file"},
		{name: "a command works without the required key of another command", args: []string{"read-all"}, want: `"mode":"fast","type":"plain"}plain`},
		{name: "a flag of another command is refused", args: []string{"read-all", "--greeting=a"}, want: `checking flag "greeting"`},
		{name: "the file can hold a key of another command", args: []string{"read-all"}, file: "greeting: a\nmode: slow\n", want: `"mode":"slow"`},
		{name: "a wrong value of another command in the file is refused", args: []string{"write", "--greeting=a"}, file: "mode: x\n", want: `entry "mode"`},
		{name: "a command that uses a general key gets its value", args: []string{"write", "--greeting=a", "--memo-dir=b"}, want: `"memoDir":"b"`},
		{name: "a command that does not use a general key takes the flag", args: []string{"read-all", "--memo-dir=b"}, want: `{"mode":"fast","type":"plain"}plain`},
		{name: "a command that does not use a general key still refuses a wrong value", args: []string{"read-all", "--retries=b"}, want: wrongNumber},
		{name: "a missing config file that the user names is refused", args: []string{"read-all", "--config-file=/no/file.yaml"}, want: `reading config file "/no/file.yaml": ` + missingFile},
	} {
		t.Run(run.name, func(t *testing.T) { run.check(t, bin) })
	}

	for words, want := range map[string]string{
		"read-all":                                   `{"mode":"fast","type":"plain"}plain`,
		"write --greeting=a --memo-dir=b":            `"memoDir":"b"`,
		"write --greeting=a":                         "resolving memoDir: its default needs homeDir, set memoDir with --memo-dir, DEMO_MEMO_DIR or the config file, or set homeDir with --home-dir or DEMO_HOME",
		"write --greeting=a --home-dir=a":            `"memoDir":"a/memos"`,
		"write --greeting=a --home-dir= --mode=slow": "resolving memoDir: its default needs homeDir",
		"write":                         "resolving greeting: set it with the argument greeting, DEMO_GREETING or the config file\nresolving memoDir: its default needs homeDir",
		"read-all --mode=x --retries=b": "reading mode from --mode: parsing mode \"x\": the values are fast, slow\n" + wrongNumber,
	} {
		t.Run("the words "+words+" without a home directory", func(t *testing.T) {
			run := exec.Command(bin, strings.Fields(words)...)
			run.Env = []string{}

			out, _ := run.CombinedOutput()
			if !strings.Contains(strings.ReplaceAll(string(out), ": required config key has no value", ""), want) {
				t.Errorf("the output misses %s\n%s", want, out)
			}
		})
	}
}

func TestAWrongCommandInTheSpecIsRefusedByName(t *testing.T) {
	const (
		text          = ":\n  type: string"
		inRead        = "\n  x-commands:\n    - read"
		inWrite       = "\n  x-commands:\n    - write"
		argOfWrite    = "\n  x-argument-of:\n    - write"
		read          = "      x-commands:\n        - read\n"
		readAndWrite  = read + "        - write\n"
		twoSimilar    = "      x-commands:\n        - read-all\n        - readAll\n"
		generalConfig = "file" + text + "\n  format: config-file\n  default: \"{dir}/a\"\n  x-general: true\n"
	)

	for name, test := range map[string]struct{ properties, rest, want string }{
		"a command that the Spec schema does not name": {
			"addr" + text + "\n  x-commands:\n    - reed", read,
			`mapping key "addr": x-commands names "reed", the commands are read`,
		},
		"a key that names no command": {
			"addr" + text, read,
			`mapping key "addr": it names no command in x-commands, only a key with x-general: true belongs to every command`,
		},
		"a key that names a command while the Spec schema names none": {
			"addr" + text + inRead, "",
			`mapping key "addr": x-commands names "read" and the Spec schema names no command`,
		},
		"a general config file whose default names a key of one command": {
			"dir" + text + inRead + "\n" + generalConfig + "word" + text + inRead, read,
			`mapping key "file": every command reads its default, so the key "dir" in the default needs x-general: true as well`,
		},
		"an argument of a command that does not read the key": {
			"addr" + text + inRead + argOfWrite, readAndWrite,
			`mapping key "addr": x-argument-of names "write", the commands that read the key are read`,
		},
		"an argument of a program without commands": {
			"addr" + text + argOfWrite, "",
			`mapping key "addr": x-argument-of names "write", the commands that read the key are none`,
		},
		"a default that names a key of another command": {
			"addr" + text + inWrite + "\nurl" + text + "\n  default: \"http://{addr}\"" + inRead + "\n    - write", readAndWrite,
			`mapping key "url": the command read reads it without "addr", which it depends on`,
		},
		"two commands with one name": {
			"addr" + text + "\n  x-commands:\n    - read-all", twoSimilar,
			`reading the Spec schema: the commands "read-all" and "readAll" give one name`,
		},
		"a visible key that copies a secret key": {
			"token" + text + "\n  x-secret: true\nurl" + text + "\n  default: \"http://{token}\"", "",
			`mapping key "url": default "http://{token}" names "token", which carries x-secret, so this key needs x-secret as well`,
		},
		"two keys with one field": {
			"homeDir" + text + "\nhome_dir" + text + "\n  x-env: A\n  x-flag: b", "",
			`mapping key "home_dir": the field home_dir already belongs to key "homeDir"`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := configgen.FromOpenAPI([]byte(specOf(test.properties)+test.rest), "demo")
			if err == nil || err.Error() != test.want {
				t.Fatalf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}

func TestALanguageWithoutCommandsRefusesThem(t *testing.T) {
	spec := specOf("addr:\n  type: string\n  x-commands:\n    - read") + "      x-commands:\n        - read\n"

	_, err := emit(t, configgen.LangPython, spec)
	if want := "the Spec schema names x-commands and the python emitter has no such rule yet"; err == nil || err.Error() != want {
		t.Fatalf("got  %v\nwant %s", err, want)
	}
}
