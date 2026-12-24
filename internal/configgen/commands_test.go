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
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/configgen"
)

const commandProperties = `
configFile: { type: string, format: config-file, default: "{homeDir}/config.yaml", x-commands: [write, read-all] }
greeting: { type: string, x-commands: [write], x-argument-of: [write] }
homeDir: { type: string, x-env: DEMO_HOME, x-commands: [write, read-all] }
mode: { type: string, enum: [fast, slow], default: fast, x-commands: [write, read-all] }
type: { type: string, default: plain, x-commands: [read-all] }
`

const commandSpec = "      x-commands: [write, read-all]\n      required: [greeting, homeDir]\n"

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

func TestEveryCommandLoadsOnlyTheKeysThatItUses(t *testing.T) {
	t.Parallel()

	bin := buildCrate(t, demoManifest, commandMain, emitted(t, configgen.LangRust, specOf(commandProperties)+commandSpec))

	for _, run := range []secretRun{
		{name: "a command needs its own required key", args: []string{"write"}, want: "resolving greeting: set it with the argument greeting, DEMO_GREETING or the config file"},
		{name: "a command works without the required key of another command", args: []string{"read-all"}, want: `"mode":"fast","type":"plain"}plain`},
		{name: "a flag of another command is refused", args: []string{"read-all", "--greeting=a"}, want: `checking flag "greeting"`},
		{name: "the file can hold a key of another command", args: []string{"read-all"}, file: "greeting: a\nmode: slow\n", want: `"mode":"slow"`},
		{name: "a wrong value of another command in the file is refused", args: []string{"write", "--greeting=a"}, file: "mode: x\n", want: `entry "mode"`},
	} {
		t.Run(run.name, func(t *testing.T) { run.check(t, bin) })
	}
}

func TestAWrongCommandInTheSpecIsRefusedByName(t *testing.T) {
	for name, test := range map[string]struct{ properties, rest, want string }{
		"a command that the Spec schema does not name": {
			"addr: { type: string, x-commands: [reed] }", "      x-commands: [read]\n",
			`mapping key "addr": x-commands names "reed", the commands are read`,
		},
		"a key that names no command": {
			"addr: { type: string }", "      x-commands: [read]\n",
			`mapping key "addr": the Spec schema and each of its keys name x-commands together, or none of them does`,
		},
		"a key that names a command while the Spec schema names none": {
			"addr: { type: string, x-commands: [read] }", "",
			`mapping key "addr": the Spec schema and each of its keys name x-commands together, or none of them does`,
		},
		"an argument of a command that does not read the key": {
			"addr: { type: string, x-commands: [read], x-argument-of: [write] }", "      x-commands: [read, write]\n",
			`mapping key "addr": x-argument-of names "write", the commands that read the key are read`,
		},
		"an argument of a program without commands": {
			"addr: { type: string, x-argument-of: [write] }", "",
			`mapping key "addr": x-argument-of names "write", the commands that read the key are none`,
		},
		"a default that names a key of another command": {
			"addr: { type: string, x-commands: [write] }\nurl: { type: string, default: \"http://{addr}\", x-commands: [read, write] }",
			"      x-commands: [read, write]\n",
			`mapping key "url": the command read reads it without "addr", which it depends on`,
		},
		"two commands with one name": {
			"addr: { type: string, x-commands: [read-all] }", "      x-commands: [read-all, readAll]\n",
			`reading the Spec schema: the commands "read-all" and "readAll" give one name`,
		},
		"a visible key that copies a secret key": {
			"token: { type: string, x-secret: true }\nurl: { type: string, default: \"http://{token}\" }", "",
			`mapping key "url": default "http://{token}" names "token", which carries x-secret, so this key needs x-secret as well`,
		},
		"two keys with one field": {
			"homeDir: { type: string }\nhome_dir: { type: string, x-env: A, x-flag: b }", "",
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
	spec := specOf("addr: { type: string, x-commands: [read] }") + "      x-commands: [read]\n"

	_, err := emit(t, configgen.LangGo, spec)
	if want := "the Spec schema names x-commands and the go emitter has no such rule yet"; err == nil || err.Error() != want {
		t.Fatalf("got  %v\nwant %s", err, want)
	}
}
