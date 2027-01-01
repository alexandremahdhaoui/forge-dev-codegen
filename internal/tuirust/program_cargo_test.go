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
	demo         = "../../demo/tui-rust"
	callsFile    = "controllers.yaml"
	commandsFile = "src/driver/cli/cli.yaml"
	commandsCell = "src/driver/cli/forge-dev.yaml"
	document     = "src/driver/tui/tui.yaml"
	cellFile     = "src/driver/tui/forge-dev.yaml"
	driver       = "src/driver/tui/mod.rs"
	editor       = "src/adapter/zz_generated_editor_of_the_screen.rs"
	changes      = "src/driver/cli/zz_generated_changes.rs"
	bodies       = "src/controller/board_controller.rs"
	archive      = "src/controller/archive_controller.rs"
	mainFile     = "src/bin/zz_generated_demo_tui_rust.rs"

	typesOfWords = `types:
  Action:
    enum:
      - stop
  Command:
    action: Action
  Help:
    key: string
    description: string
  Look:
    enum:
      - plain
      - strong
      - quiet
      - good
      - warning
      - bad
  Next:
    picture: Picture
    isLast: boolean
  Picture:
    lines:
      list: Row
    selected: integer
    keys:
      list: Help
    input:
      optional: string
  Piece:
    text: string
    style: Look
  Row:
    parts:
      list: Piece
  Words:
    words: string
controllers:
  Screen:
    methods:
      act:
        input: Command
        answer: Next
      open:
        answer: Next
      refresh:
        answer: Next
  Word:
    methods:
      say:
        input: Words
        answer: Next
errors:
  wordIsUnknown:
    message: the word is unknown
`

	documentOfWords = `tickMs: 1
keys:
  stop:
    - "'"
    - "\\"
calls:
  key:
    method: Screen.act
    request:
      action: key
    reply:
      picture: frame
      isLast: ends
  line:
    method: Word.say
    request:
      words: text
    reply:
      picture: frame
      isLast: ends
  start:
    method: Screen.open
    reply:
      picture: frame
      isLast: ends
  tick:
    method: Screen.refresh
    reply:
      picture: frame
      isLast: ends
`
)

func copyOfTheDemo(t *testing.T) string {
	t.Helper()

	return programtest.CopyFiles(t, demo, "Cargo.toml", "forge.yaml", "forge-dev.yaml", "wiring.yaml", "tests/terminal.rs", callsFile, commandsFile, commandsCell, document, cellFile, bodies, archive)
}

func programOfWords(t *testing.T) string {
	t.Helper()

	root := programtest.CopyFiles(t, demo, "Cargo.toml", "forge.yaml", "forge-dev.yaml", "wiring.yaml", cellFile)
	programtest.Write(t, root, callsFile, typesOfWords)
	programtest.Write(t, root, document, documentOfWords)
	programtest.Write(t, root, "src/controller/word_controller.rs", `use crate::controller::{ControllerError, WordControllerImpl, WordMethods};
use crate::types::next::Next;
use crate::types::words::Words;

impl WordMethods for WordControllerImpl {
    fn say(&self, _input: Words) -> Result<Next, ControllerError> {
        Err(ControllerError::word_is_unknown())
    }
}
`)
	programtest.Write(t, root, "src/controller/screen_controller.rs", `use crate::controller::{ControllerError, ScreenControllerImpl, ScreenMethods};
use crate::types::command::Command;
use crate::types::next::Next;

impl ScreenMethods for ScreenControllerImpl {
    fn act(&self, _input: Command) -> Result<Next, ControllerError> {
        Err(ControllerError::word_is_unknown())
    }

    fn open(&self) -> Result<Next, ControllerError> {
        Err(ControllerError::word_is_unknown())
    }

    fn refresh(&self) -> Result<Next, ControllerError> {
        Err(ControllerError::word_is_unknown())
    }
}
`)

	return root
}

func TestTheDriverRunsInsideATerminalAndAWrongDriverFailsItsTest(t *testing.T) {
	root := copyOfTheDemo(t)
	programtest.Build(t, root)
	target := t.TempDir()

	programtest.MustCargo(t, root, target, "clippy", "--all-targets", "--", "-D", "warnings")
	programtest.MustCargo(t, root, target, "test")
	programtest.CheckLayers(t, root)

	for name, wrong := range map[string]struct{ file, old, replacement string }{
		"an_arrow_key_moves_like_its_vi_letter":                                                                   {driver, "Input::Char('j') | Input::Down =>", "Input::Char('j') =>"},
		"the_variable_no_color_removes_every_color_and_an_empty_one_removes_none":                                 {driver, "!value.is_empty()", "value.is_empty()"},
		"the_screen_scrolls_so_that_the_selected_line_is_always_visible":                                          {driver, ".with_selected(Some(selected))", ".with_selected(None)"},
		"a_list_that_is_longer_than_the_window_shows_the_selected_line_at_its_start_in_its_middle_and_at_its_end": {driver, ".scroll_padding(height / 2)", ""},
		"a_line_with_wide_characters_is_cut_at_the_last_column_and_never_in_the_middle_of_a_character":            {driver, "Rect::new(0, 0, columns, rows)", "Rect::new(0, 0, columns + 1, rows)"},
		"a_typed_text_that_is_wider_than_the_terminal_shows_its_end":                                              {driver, ".right_aligned()", ""},
		"a_typed_text_with_wide_characters_shows_its_end_and_keeps_the_cursor_in_the_window":                      {driver, "u16::try_from(row.width())", "u16::try_from(row.to_string().chars().count())"},
		"a_line_that_is_wider_than_the_terminal_is_cut_and_the_next_line_stays_in_its_row":                        {driver, "Rect::new(0, 0, columns, rows)", "Rect::new(0, 0, columns + 1, rows)"},
		"a_new_window_size_draws_the_frame_again_without_the_controller":                                          {driver, "Event::Resize(..) => return", "Event::Resize(0, _) => return"},
		"the_driver_listens_for_a_new_window_size_before_the_first_frame":                                         {driver, "event::poll(Duration::ZERO).map_err(|source| self.unreadable(source))?;", ""},
		"a_typed_text_stands_in_the_selected_line_and_enter_hands_it_to_the_controller":                           {driver, "text.push(letter);", "text.insert(0, letter);"},
		"backspace_erases_one_character_and_escape_closes_the_input_without_the_typed_text":                       {driver, "text.pop();", "text.push('x');"},
		"ticks_in_the_middle_of_the_typing_keep_the_typed_characters":                                             {driver, "if typed.is_none() || frame.input.is_none() {", "if !frame.lines.is_empty() {"},
		"a_key_that_leaves_the_input_alone_keeps_the_typed_characters":                                            {driver, "true => keep_the_typed_text(typed, &next.frame),", "true => typed.clone_from(&next.frame.input),"},
		"a_step_opens_its_file_in_the_editor_of_the_user_and_the_screen_comes_back":                               {driver, "terminal::disable_raw_mode().and(shown)", "shown"},
		"an_editor_that_fails_or_a_missing_file_is_told_on_the_screen":                                            {editor, "match status.success() {", "match true {"},
		"the_flag_force_runs_the_command_in_a_terminal_without_a_screen":                                          {mainFile, "if !force && ", "if "},
		"the_command_without_a_terminal_asks_on_the_command_line_as_before":                                       {driver, "stdin().is_terminal() && stdout().is_terminal()", "stdin().is_terminal() && stdout().is_terminal() || true"},
		"nothing_changes_before_y_and_the_screen_shows_the_list_of_the_command_line":                              {driver, "Answer::No => return Ok(Some(\"declined\")),", "Answer::No => {}"},
		"a_key_that_was_pressed_before_the_list_is_visible_never_answers_the_question":                            {driver, "while event::poll(Duration::ZERO).map_err(|source| self.unreadable(source))? {", "while self.screen.is_none() {"},
		"y_performs_the_changes_and_the_program_prints_the_list_after_the_screen":                                 {driver, "self.report.push(text.clone());", ""},
		"a_failed_change_stands_on_the_screen_and_in_the_printed_list":                                            {driver, "self.report.push(format!(", "drop(format!("},
		"a_list_that_changed_after_the_review_needs_a_second_answer":                                              {changes, "if review.changes != approved.changes {", "if review.changes.len() != approved.changes.len() {"},
		"a_driver_bound_and_dropped_without_serve_restores_the_terminal":                                          {driver, "if self.screen.take().is_some() {", "if self.screen.take().is_none() {"},
		"control_c_stops_the_loop_and_restores_the_terminal":                                                      {driver, "EnableLineWrap, LeaveAlternateScreen);", "EnableLineWrap, DisableLineWrap, LeaveAlternateScreen);"},
		"a_termination_signal_ends_the_program_at_once_and_restores_the_terminal":                                 {mainFile, "driver.stop_with(stopped);", "drop(stopped);"},
	} {
		right := programtest.Read(t, root, wrong.file)
		programtest.Change(t, root, wrong.file, wrong.old, wrong.replacement)

		out, err := programtest.Cargo(t, root, target, "test", "--test", "terminal", "--", "--exact", name)
		if err == nil || !strings.Contains(out, name+" ... FAILED") {
			t.Errorf("the test %s accepts a wrong program: %v\n%s", name, err, out)
		}

		programtest.Write(t, root, wrong.file, right)
	}
}

func TestADriverOfServeWithTheNamesOfTheProgramCompiles(t *testing.T) {
	root := programOfWords(t)
	programtest.Set(t, root, "forge-dev.yaml", "layout cells", "- driver/tui")
	programtest.Set(t, root, "wiring.yaml", "drivers", "tui:\n  enabled: true")

	programtest.Change(t, root, callsFile, "    selected: integer\n", "    place: integer\n")

	if _, err := programtest.GenerateCell(t, root, "driver/tui"); err == nil || !strings.Contains(err.Error(), "Frame") {
		t.Fatalf("a field of the picture has another name than the field of a frame, and the generator accepts it: %v", err)
	}

	programtest.Change(t, root, callsFile, "    place: integer\n", "    selected: integer\n")

	right := programtest.Read(t, root, callsFile)
	programtest.Set(t, root, callsFile, "types Next edits", "optional: string")

	if _, err := programtest.GenerateCell(t, root, "driver/tui"); err == nil || !strings.Contains(err.Error(), "the screen never reads Next.edits, the fields of a step are applies, edits, ends, frame and state, edits needs the key command") {
		t.Fatalf("only the main of a command hands an editor to the driver, and the generator accepts the field without a command: %v", err)
	}

	programtest.Write(t, root, callsFile, right)
	programtest.Build(t, root)
	programtest.MustCargo(t, root, t.TempDir(), "clippy", "--all-targets", "--", "-D", "warnings")
}

func TestAScreenWhoseCommandHasNoFlagsNeedsATerminal(t *testing.T) {
	root := programOfWords(t)
	programtest.Write(t, root, commandsCell, programtest.Read(t, demo, commandsCell))
	programtest.Set(t, root, commandsCell, "wiring", "")
	programtest.Set(t, root, document, "command", "words")
	programtest.Build(t, root)
	programtest.MustCargo(t, root, t.TempDir(), "clippy", "--all-targets", "--", "-D", "warnings")

	programtest.Set(t, root, callsFile, "settings", "notesDir:\n  type: string\n  format: directory\n  default: /notes\n  description: Directory that holds the notes")
	programtest.Set(t, root, callsFile, "types Directory", "enum:\n  - notesDir")
	programtest.Set(t, root, callsFile, "types Note", "directory: Directory\npath: string")
	programtest.Set(t, root, callsFile, "types Next edits", "optional: Note")
	programtest.Build(t, root)

	target := t.TempDir()
	programtest.MustCargo(t, root, target, "clippy", "--all-targets", "--", "-D", "warnings")

	out, err := programtest.Cargo(t, root, target, "run", "--quiet", "--", "words")
	if err == nil || !strings.Contains(out, "opening the screen of the command words: the input and the output must be a terminal") {
		t.Fatalf("the screen opens without a terminal: %v\n%s", err, out)
	}
}

func TestAScreenBesideAToolForAgentsWithASecretFlagCompiles(t *testing.T) {
	root := copyOfTheDemo(t)
	programtest.Set(t, root, callsFile, "types Start token", "type: string\nx-secret: true")
	programtest.Set(t, root, commandsFile, "parameters token", "type: string\nx-secret: true\ndescription: Token of the board")
	programtest.Set(t, root, commandsFile, "parameters force", "type: boolean\ndefault: false\ndescription: Also save a board that another program changed")
	programtest.Set(t, root, callsFile, "types Start force", "boolean")
	programtest.Set(t, root, commandsFile, "commands setup parameters", "- force\n- rows\n- title\n- token")
	programtest.Set(t, root, commandsFile, "commands setup mcp", "enabled: true\nreadOnly: false")

	if _, err := programtest.GenerateCell(t, root, "driver/cli"); err != nil {
		t.Fatal(err)
	}

	for name, content := range must(t, root, "driver/cli", "driver/tui") {
		programtest.Write(t, root, name, content)
	}

	if _, err := programtest.GenerateRoot(t, root); err == nil || !strings.Contains(err.Error(), "the screen starts with Board.begin: Start.force gets no value") {
		t.Fatalf("the flag --force never opens the screen, and the first input holds it: %v", err)
	}

	programtest.Set(t, root, callsFile, "types First", "rows:\n  list: string\ntitle: string\ntoken:\n  type: string\n  x-secret: true")
	programtest.Set(t, root, callsFile, "controllers Board methods begin input", "First")
	programtest.Change(t, root, bodies, "use crate::types::start::Start;", "use crate::types::first::First;\nuse crate::types::start::Start;")
	programtest.Change(t, root, bodies, "input: Start)", "input: First)")
	programtest.Change(t, root, bodies, "                applies: Some(Start {", "                applies: Some(Start {\n                    force: false,\n                    token: String::new(),")
	programtest.Build(t, root)
	programtest.MustCargo(t, root, t.TempDir(), "clippy", "--lib", "--bins", "--", "-D", "warnings")
}

func must(t *testing.T, root string, cells ...string) map[string]string {
	t.Helper()

	all := map[string]string{}

	for _, cell := range cells {
		files, err := programtest.GenerateCell(t, root, cell)
		if err != nil {
			t.Fatal(err)
		}

		for name, content := range files {
			all[name] = content
		}
	}

	return all
}

func TestWhatATerminalCannotDoIsRefusedByName(t *testing.T) {
	const press = "controllers Board methods press"

	for what, tc := range map[string]struct{ file, at, to, want string }{
		"no tick":                              {document, "tickMs", "", "tickMs is 0, and it is a number from 1 to 60000"},
		"the width of an old document":         {document, "width", "12", `unknown key "width"`},
		"the height of an old document":        {document, "height", "6", `unknown key "height"`},
		"the prompt of an old document":        {document, "prompt", "enter", `unknown key "prompt"`},
		"a command that is no name":            {document, "command", "Set Up", `command "Set Up": the name is not one or two words in kebab case`},
		"the command of the servers":           {document, "command", "serve", `command "serve": the name is reserved, hexagonal-rust adds it to every tool with a server`},
		"a key that no keyboard has":           {document, "keys quit", "- quit", `keys.quit: "quit" is no key, a key is one character or one of backspace, down, enter, escape, left, right, space, up`},
		"one key for two actions":              {document, "keys quit", "- h", `keys.left and keys.quit both hold the key "h"`},
		"an action without a key":              {document, "keys quit", "[]", "keys.quit"},
		"an action that the program lacks":     {document, "keys jump", "- x", "keys names jump, the values of Key in controllers.yaml are "},
		"a value of the program without a key": {document, "keys quit", "", "keys gives no key to quit, a value of Key in controllers.yaml"},
		"the key of the old document":          {document, "controller", "board", `unknown key "controller"`},
		"an input without a method":            {document, "calls tick", "", "the input tick has no entry in calls"},
		"no first frame":                       {document, "calls start", "", "the input start has no entry in calls"},
		"an unknown input":                     {document, "calls mouse", "method: Board.tick", "calls names mouse, the inputs are apply, key, line, start, tick"},
		"calls in the layout":                  {cellFile, "layout", "calls:\n  tick:\n    method: Board.tick", "calls stands in the terminal document"},
		"a method without an answer":           {callsFile, press + " answer", "", "the input key calls Board.press: the method has no answer, and the terminal needs the next step"},
		"a method that answers a list":         {callsFile, press + " answer", "list: Step", "the method answers a list"},
		"a method that answers a boolean":      {callsFile, press + " answer", "boolean", "the method answers boolean, and this driver needs an answer with fields, answer a name below types"},
		"a method that gives a stream":         {callsFile, press + " answer", "=> stream", "the method gives a stream"},
		"no key":                               {document, "keys", "", "keys is missing, it maps each action to its keys"},
		"a method that changes something":      {callsFile, press, "input: KeyPress\nchanges: true", "the input key calls Board.press: the method changes something, and only a command can show the changes and ask, name the method in calls.apply"},
		"a method that needs a subject":        {callsFile, press + " subject", "true", "a terminal carries no ticket"},
		"a step that never ends":               {callsFile, "types Step ends", "", "Step.ends has no field in Step"},
		"a typed text without its field":       {callsFile, "types Typed text", "", "the text of a line has no field in Typed"},
		"a frame without the typed text":       {callsFile, "types Frame input", "", "Frame.input has no field in Frame"},
		"a style that the generator lacks":     {callsFile, "types Style enum", "- plain\n- strong\n- quiet\n- good\n- warning\n- bad\n- pink", `Style has the value "pink"`},
		"a field that the screen never reads":  {callsFile, "types Step edit", "optional: string", "the screen never reads Step.edit, the fields of a step are applies, edits, ends, frame and state"},
		"a file without its directory":         {callsFile, "types Step edits", "optional: string", "edits of a step is optional of string, and a screen needs an optional type with the field directory"},
		"a directory that is any text":         {callsFile, "types EditedFile directory", "string", "whose enum names settings with format: directory, and the field path"},
		"changes without their field":          {callsFile, "types Step applies", "", "Step.applies has no field in Step"},
		"changes with another input":           {callsFile, "types Step applies", "optional: Tick", "outside it is Start, and in controllers.yaml it is Tick"},
		"changes that nobody applies":          {document, "calls apply", "", "the screen never reads Step.applies"},
		"a result without changes":             {document, "calls apply", "", "Tick.applied gets no value, because calls names no method for apply"},
		"a result that the program lacks":      {callsFile, "types Applied enum", "- performed\n- declined", `outside it can be "failed", and Applied has only performed, declined`},
		"a state that the step lacks":          {callsFile, "types Step state", "", "KeyPress.state gets no value, because the step of Board.begin has no field state"},
		"another state in an input":            {callsFile, "types KeyPress state", "Start", "the state of the screen and KeyPress.state: outside it is BoardState, and in controllers.yaml it is Start"},
		"a state without a type of its own":    {callsFile, "types Step state", "string", "Step.state is string, and the state of a screen needs a name below types"},
		"a frame in an input":                  {callsFile, "types KeyPress frame", "Frame", "KeyPress.frame gets no value, the request carries key, state"},
		"changes without a command":            {document, "command", "", "the input apply calls Archive.save: only a screen of a command can change something, name the command in command"},
		"a method that changes nothing":        {document, "calls apply method", "Board.tick", "the input apply calls Board.tick: the method changes nothing"},
		"a mapping for the changes":            {document, "calls apply request", "notes: text", "this method reads none of them, remove both"},
		"a mapping for the flags":              {document, "calls start request", "notes: text", "the parameters of the command fill the input by their names, remove request"},
	} {
		t.Run(what, func(t *testing.T) {
			root := copyOfTheDemo(t)

			if strings.HasSuffix(tc.at, "subject") {
				programtest.Set(t, root, callsFile, "login", "adapters:\n  - secret")
			}

			if strings.HasSuffix(tc.to, "changes: true") {
				programtest.Set(t, root, callsFile, "controllers Board ports", "- kind: writeFile\n  spec:\n    directory: homeDir")
			}

			programtest.Set(t, root, tc.file, tc.at, tc.to)

			_, err := programtest.GenerateCell(t, root, "driver/tui")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("wanted a refusal that holds %q, got %v", tc.want, err)
			}

			t.Log(err)
		})
	}
}

func TestAWrongCommandOfAScreenIsRefusedByName(t *testing.T) {
	for what, tc := range map[string]struct{ file, at, to, want string }{
		"a wired screen":                {"wiring.yaml", "drivers", "tui:\n  enabled: true", "the command setup starts this driver and nothing can switch it off, remove the entry"},
		"a preview":                     {commandsFile, "commands look", "description: Show the changes\npreview: setup", "the command look of cli.yaml has no flag --force to run without the screen"},
		"another command":               {commandsFile, "commands look", "description: Save the board\nparameters:\n  - rows\n  - title\ncalls: Archive.save", ""},
		"a directory without a setting": {callsFile, "types EditedDirectory enum", "- boardDir\n- dataDir", `the screen of the command setup edits a file below "dataDir", and no parameter with format: directory has this name, the names are boardDir, homeDir`},
	} {
		t.Run(what, func(t *testing.T) {
			root := copyOfTheDemo(t)
			programtest.Set(t, root, tc.file, tc.at, tc.to)

			if tc.file == commandsFile {
				programtest.Set(t, root, document, "command", "look")
			}

			for name, content := range must(t, root, "driver/cli", "driver/tui") {
				programtest.Write(t, root, name, content)
			}

			_, err := programtest.GenerateRoot(t, root)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("wanted %q, got %v", tc.want, err)
			}
		})
	}
}

func TestASecondTerminalDocumentIsRefused(t *testing.T) {
	root := copyOfTheDemo(t)
	programtest.Write(t, root, document, programtest.Read(t, root, document)+"---\nplant: true\n")

	if _, err := programtest.GenerateCell(t, root, "driver/tui"); err == nil || !strings.Contains(err.Error(), "the file holds a second document after ---") {
		t.Fatalf("a second document gives %v", err)
	}
}

func TestACrateThatCargoTomlLacksIsRefusedByName(t *testing.T) {
	root := copyOfTheDemo(t)
	programtest.Change(t, root, "Cargo.toml", "\nratatui = ", "\nother-ratatui = ")

	if _, err := programtest.GenerateCell(t, root, "driver/tui"); err == nil || !strings.Contains(err.Error(), "Cargo.toml names no ratatui under [dependencies]") {
		t.Fatalf("the missing crate was not refused by name: %v", err)
	}
}

func TestTheManifestNamesTheCallsAndTheScreenOrTheTick(t *testing.T) {
	const (
		screen = "    screen:\n      apply: Archive.save\n      command: setup\n      directories:\n      - boardDir\n      start: Board.begin\n"
		tick   = "default: 1\n"
	)

	words := programOfWords(t)

	for _, tc := range []struct {
		root, unwanted string
		want           []string
	}{
		{copyOfTheDemo(t), "tick_ms", []string{"- Archive.save", "- Board.begin", "- Board.enter", "- Board.press", "- Board.tick", "type: TuiDriver", "module: driver::tui", screen}},
		{words, "screen:", []string{"- Screen.act", "- Screen.open", "- Screen.refresh", "- Word.say", "tick_ms", tick}},
	} {
		manifest := must(t, tc.root, "driver/tui")["src/driver/tui/zz_generated_cell.yaml"]

		for _, want := range tc.want {
			if !strings.Contains(manifest, want) {
				t.Errorf("the manifest lacks %q\n%s", want, manifest)
			}
		}

		for _, unwanted := range []string{tc.unwanted, "controllers:", "protocol:", "- BoardController"} {
			if strings.Contains(manifest, unwanted) {
				t.Errorf("the manifest holds %q\n%s", unwanted, manifest)
			}
		}
	}
}
