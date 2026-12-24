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

package tuirust_test

import (
	"strings"
	"testing"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/programtest"
)

const (
	demo      = "../../demo/tui-rust"
	callsFile = "controllers.yaml"
	document  = "src/driver/tui/tui.yaml"
	cellFile  = "src/driver/tui/forge-dev.yaml"
	driver    = "src/driver/tui/mod.rs"
	bodies    = "src/controller/board_controller.rs"
)

func copyOfTheDemo(t *testing.T) string {
	t.Helper()

	return programtest.CopyFiles(t, demo, "Cargo.toml", "forge.yaml", "forge-dev.yaml", "wiring.yaml", "tests/terminal.rs", callsFile, document, cellFile, bodies)
}

func TestTheDriverRunsInsideATerminalAndAWrongDriverFailsItsTest(t *testing.T) {
	root := copyOfTheDemo(t)
	programtest.Build(t, root)
	target := t.TempDir()

	programtest.MustCargo(t, root, target, "clippy", "--all-targets", "--", "-D", "warnings")
	programtest.MustCargo(t, root, target, "test")
	programtest.CheckLayers(t, root, target)

	for name, wrong := range map[string]struct{ old, replacement string }{
		"the_loop_draws_the_first_frame_moves_on_l_and_stops_on_q":                 {"while !step.ends", "while !step.ends || step.frame.rows.is_empty() == false"},
		"an_arrow_key_moves_like_its_vi_letter":                                    {"Input::Char('j') | Input::Down", "Input::Char('j')"},
		"escape_closes_the_prompt_and_backspace_erases_one_character":              {"text.pop();", "text.push('x');"},
		"enter_opens_a_prompt_and_a_second_enter_hands_the_line_to_the_controller": {"let text = std::mem::take(text);", "let text = std::mem::take(text).repeat(2);"},
		"a_driver_bound_and_dropped_without_serve_restores_the_terminal":           {"if !self.is_open {\n            return;", "if self.is_open {\n            return;"},
	} {
		right := programtest.Read(t, root, driver)
		programtest.Change(t, root, driver, wrong.old, wrong.replacement)

		out, err := programtest.Cargo(t, root, target, "test", "--test", "terminal", "--", "--exact", name)
		if err == nil || !strings.Contains(out, name+" ... FAILED") {
			t.Errorf("the test %s accepts a wrong driver: %v\n%s", name, err, out)
		}

		programtest.Write(t, root, driver, right)
	}
}

func TestAControllerWithItsOwnNamesAndWithoutAFrameCompiles(t *testing.T) {
	root := programtest.CopyFiles(t, demo, "Cargo.toml", "forge.yaml", "forge-dev.yaml", "wiring.yaml", cellFile)

	programtest.Write(t, root, callsFile, `types:
  Action: { enum: [stop] }
  Command: { action: Action }
  Words: { words: string }
  Picture: { lines: { list: string }, top: string, bottom: string }
  Next: { picture: Picture, isLast: boolean }
controllers:
  Word: { methods: { say: { input: Words, answer: Next } } }
  Screen: { methods: { act: { input: Command, answer: Next }, refresh: { answer: Next } } }
errors:
  wordIsUnknown: { kind: notFound, message: the word is unknown }
`)
	programtest.Write(t, root, document, `width: 1
height: 1
tickMs: 1
prompt: ":"
keys: { stop: ["'", "\\"] }
calls:
  key: { method: Screen.act, request: { action: key }, reply: { picture: frame, isLast: ends } }
  line: { method: Word.say, request: { words: text }, reply: { picture: frame, isLast: ends } }
  tick: { method: Screen.refresh, reply: { picture: frame, isLast: ends } }
`)

	_, err := programtest.GenerateCell(t, root, "driver/tui")
	if err == nil || !strings.Contains(err.Error(), "Frame") {
		t.Fatalf("the fields of the picture have other names than the fields of a frame, and the generator accepts them: %v", err)
	}

	programtest.Change(t, root, callsFile, "lines: { list: string }, top: string, bottom: string", "rows: { list: string }, status: string, message: string")
	programtest.Write(t, root, "src/controller/word_controller.rs", `use crate::controller::{ControllerError, WordController, WordControllerImpl};
use crate::types::next::Next;
use crate::types::words::Words;

impl WordController for WordControllerImpl {
    fn say(&self, _input: Words) -> Result<Next, ControllerError> {
        Err(ControllerError::word_is_unknown())
    }
}
`)
	programtest.Write(t, root, "src/controller/screen_controller.rs", `use crate::controller::{ControllerError, ScreenController, ScreenControllerImpl};
use crate::types::command::Command;
use crate::types::next::Next;

impl ScreenController for ScreenControllerImpl {
    fn act(&self, _input: Command) -> Result<Next, ControllerError> {
        Err(ControllerError::word_is_unknown())
    }

    fn refresh(&self) -> Result<Next, ControllerError> {
        Err(ControllerError::word_is_unknown())
    }
}
`)
	programtest.Build(t, root)
	programtest.MustCargo(t, root, t.TempDir(), "clippy", "--all-targets", "--", "-D", "warnings")
}

func TestWhatATerminalCannotDoIsRefusedByName(t *testing.T) {
	const (
		tick  = "  tick: { method: Board.tick }"
		press = "press: { input: KeyPress, answer: Step }"
		quit  = "  quit: [q]\n"
	)

	for what, tc := range map[string]struct{ file, old, replacement, want string }{
		"a width of zero":                      {document, "width: 12", "width: 0", "width is 0, and it is a number from 1 to 200"},
		"a height above the limit":             {document, "height: 6", "height: 201", "height is 201"},
		"no tick":                              {document, "tickMs: 100\n", "", "tickMs is 0, and it is a number from 1 to 60000"},
		"no prompt":                            {document, "prompt: enter\n", "", `prompt: "" is no key`},
		"a key that no keyboard has":           {document, quit, "  quit: [quit]\n", `keys.quit: "quit" is no key, a key is one character or one of backspace, down, enter, escape, left, right, space, up`},
		"one key for two actions":              {document, quit, "  quit: [h]\n", `keys.left and keys.quit both hold the key "h"`},
		"the key of the prompt for an action":  {document, quit, "  quit: [enter]\n", `prompt and keys.quit both hold the key "enter"`},
		"an action without a key":              {document, quit, "  quit: []\n", "keys.quit"},
		"an action that the program lacks":     {document, quit, quit + "  jump: [x]\n", `outside it can be "jump", and Key has only`},
		"a value of the program without a key": {document, quit, "", "keys gives no key to quit, a value of Key in controllers.yaml"},
		"the key of the old document":          {document, "width: 12", "controller: board\nwidth: 12", `unknown key "controller"`},
		"an input without a method":            {document, tick, "", "the input tick has no entry in calls"},
		"an unknown input":                     {document, tick, tick + "\n  mouse: { method: Board.tick }", "calls names mouse, the inputs are key, line, tick"},
		"calls in the layout":                  {cellFile, "generate:\n", "layout: { calls: { tick: { method: Board.tick } } }\ngenerate:\n", "calls stands in the terminal document"},
		"a method without an answer":           {callsFile, press, "press: { input: KeyPress }", "the input key calls Board.press: the method has no answer, and the terminal needs the next step"},
		"a method that answers a list":         {callsFile, press, "press: { input: KeyPress, answer: { list: Step } }", "the method answers a list"},
		"a method that answers a boolean":      {callsFile, press, "press: { input: KeyPress, answer: boolean }", "the method answers boolean, and this driver needs an answer with fields, answer a name below types"},
		"a method that gives a stream":         {callsFile, press, "press: { input: KeyPress, stream: Step }", "the method gives a stream"},
		"no key":                               {document, "keys:\n  left: [h, left]\n  down: [j, down]\n  up: [k, up]\n  right: [l, right]\n  act: [a]\n  end-turn: [space]\n" + quit, "", "keys is missing, it maps each action to its keys"},
		"a method that changes something":      {callsFile, "    methods:\n      enter: { input: Line, answer: Step }\n      " + press + "\n", "    ports:\n      - kind: writeFile\n        spec:\n          directory: homeDir\n    methods:\n      enter:\n        input: Line\n        answer: Step\n      press:\n        input: KeyPress\n        changes: true\n", "only a command can show the changes and ask"},
		"a method that needs a subject":        {callsFile, press, "press: { input: KeyPress, answer: Step, subject: true }", "a terminal carries no ticket"},
		"a step that never ends":               {callsFile, "Step: { frame: Frame, ends: boolean }", "Step: { frame: Frame }", "Step.ends has no field in Step"},
		"a line without its text":              {callsFile, "Line: { frame: Frame, text: string }", "Line: { frame: Frame }", "the text of a line has no field in Line"},
		"a crate that is missing":              {"Cargo.toml", "\ncrossterm = ", "\nother-crossterm = ", "Cargo.toml names no crossterm under [dependencies]"},
	} {
		t.Run(what, func(t *testing.T) {
			root := copyOfTheDemo(t)

			if strings.Contains(tc.replacement, "subject: true") {
				programtest.Change(t, root, callsFile, "errors:\n", "login: { adapters: [secret] }\nerrors:\n")
			}

			if strings.Contains(tc.replacement, "changes: true") {
				programtest.Change(t, root, callsFile, "types:\n", "settings:\n  homeDir:\n    type: string\n    format: directory\n    x-env: HOME\n    description: Home directory of the user\ntypes:\n")
			}

			programtest.Change(t, root, tc.file, tc.old, tc.replacement)

			_, err := programtest.GenerateCell(t, root, "driver/tui")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("wanted a refusal that holds %q, got %v", tc.want, err)
			}

			t.Log(err)
		})
	}
}

func TestTheManifestNamesTheCallsAndTheTickOfTheDriver(t *testing.T) {
	files, err := programtest.GenerateCell(t, copyOfTheDemo(t), "driver/tui")
	if err != nil {
		t.Fatal(err)
	}

	manifest := files["src/driver/tui/zz_generated_cell.yaml"]

	for _, want := range []string{"- Board.enter", "- Board.press", "- Board.tick", "type: TuiDriver", "module: driver::tui", "default: 100"} {
		if !strings.Contains(manifest, want) {
			t.Errorf("the manifest lacks %q\n%s", want, manifest)
		}
	}

	for _, unwanted := range []string{"controllers:", "protocol:", "- BoardController"} {
		if strings.Contains(manifest, unwanted) {
			t.Errorf("the manifest holds %q\n%s", unwanted, manifest)
		}
	}
}
