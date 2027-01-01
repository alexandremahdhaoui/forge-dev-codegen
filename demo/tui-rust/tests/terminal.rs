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

#![allow(clippy::disallowed_macros, clippy::disallowed_methods, clippy::disallowed_types)]

use std::collections::BTreeMap;
use std::fs::File;
use std::io::{Read, Write};
use std::os::unix::fs::PermissionsExt;
use std::path::{Path, PathBuf};
use std::process::{Child, ChildStdin, Command, Output, Stdio};
use std::sync::mpsc::{channel, Receiver, RecvTimeoutError};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use demo_tui_rust::adapter::board_reads_system::BoardReadsSystem;
use demo_tui_rust::adapter::editor_of_the_screen::EditorOfTheScreen;
use demo_tui_rust::controller::{BoardController, BoardControllerPorts, BoardControllerWithPorts, ControllerError};
use demo_tui_rust::driver::tui::{TuiDriver, TuiDriverConfig, TuiDriverError, TuiDriverParts};
use demo_tui_rust::types::board_ports::BoardSettings;
use demo_tui_rust::types::board_state::BoardState;
use demo_tui_rust::types::frame::Frame;
use demo_tui_rust::types::key_press::KeyPress;
use demo_tui_rust::types::part::Part;
use demo_tui_rust::types::start::Start;
use demo_tui_rust::types::step::Step;
use demo_tui_rust::types::style::Style;
use demo_tui_rust::types::tick::Tick;
use demo_tui_rust::types::typed::Typed;

const CHILD: &str = "a_scenario_inside_the_terminal";
const SCENARIO: &str = "TERMINAL_SCENARIO";
const PROGRAM: &str = env!("CARGO_BIN_EXE_demo-tui-rust");
const PATIENCE: Duration = Duration::from_secs(60);
const END_OF_A_FRAME: &str = "[?2026l";
const SHOWN_CURSOR: &str = "\u{1b}[?25h";
const ENTER_SCREEN: &str = "\u{1b}[?1049h";
const LEAVE_SCREEN: &str = "\u{1b}[?1049l";
const CUT_LONG_LINES: &str = "\u{1b}[?7l";
const WRAP_LONG_LINES: &str = "\u{1b}[?7h";
const ANY_COLOR: &str = "\u{1b}[38;5;";
const BOLD: &str = "\u{1b}[1m";
const PLAIN: Look = Look {
    is_strong: false,
    is_quiet: false,
    color: None,
};
const STRONG: Look = Look { is_strong: true, ..PLAIN };
const QUIET: Look = Look { is_quiet: true, ..PLAIN };
const RED: Look = Look { color: Some(1), ..PLAIN };
const GREEN: Look = Look { color: Some(2), ..PLAIN };
const YELLOW: Look = Look { color: Some(3), ..PLAIN };
const CONTROL_C: &str = "\u{3}";
const ESCAPE: &str = "\u{1b}";
const DOWN: &str = "\u{1b}[B";
const NO_TICK: i64 = 600_000;
const STATUS_ROW: u16 = 7;
const MESSAGE_ROW: u16 = 8;
const LAST_ROW: u16 = 24;
const KEYS: &str = "hjkl move   enter write   e edit   s save   q quit   ";

#[derive(Clone, Copy, Debug, PartialEq)]
struct Look {
    is_strong: bool,
    is_quiet: bool,
    color: Option<u8>,
}

#[derive(Clone, Debug)]
struct Screen {
    cells: BTreeMap<(u16, u16), (String, Look)>,
    place: (u16, u16),
    look: Look,
    shows_the_cursor: bool,
}

struct Terminal {
    script: Child,
    keys: ChildStdin,
    output: Receiver<Vec<u8>>,
    seen: Vec<u8>,
}

struct Closed {
    text: String,
}

struct Program<'a> {
    home: &'a Path,
    flags: &'a str,
    size: Option<(u16, u16)>,
    variables: &'a [(&'a str, &'a str)],
}

impl Program<'_> {
    fn open(self) -> Terminal {
        let mut script = Command::new("script");
        script
            .env_clear()
            .env("PATH", "/usr/bin:/bin")
            .env("HOME", self.home)
            .envs(self.variables.iter().copied())
            .current_dir(self.home);

        let size = self
            .size
            .map(|(columns, lines)| format!("stty cols {columns} rows {lines}; "))
            .unwrap_or_default();

        Terminal::start(
            script,
            &format!("echo TERMINAL=$(tty); {size}sh -c 'echo PROGRAM=$$; exec \"{PROGRAM}\" setup {}'", self.flags),
        )
    }
}

fn program(home: &Path) -> Program<'_> {
    Program {
        home,
        flags: "",
        size: None,
        variables: &[],
    }
}

impl Terminal {
    fn open(scenario: &str) -> Self {
        let test = std::env::current_exe().expect("the path of this test");
        let mut script = Command::new("script");
        script.env(SCENARIO, scenario);

        Self::start(
            script,
            &format!("echo TERMINAL=$(tty); '{}' --exact {CHILD} --ignored --nocapture", test.display()),
        )
    }

    fn text(&self) -> String {
        String::from_utf8_lossy(&self.seen).into_owned()
    }

    fn resize(&self, columns: u16, lines: u16) {
        let text = self.text();
        let resized = Command::new("stty")
            .args(["-F", setting(&text, "TERMINAL=")])
            .args(["cols", &columns.to_string(), "rows", &lines.to_string()])
            .status()
            .expect("the program stty");

        assert!(resized.success(), "{text:?}");
    }

    fn terminate_the_program(&self) {
        let text = self.text();
        let sent = Command::new("kill")
            .args(["-TERM", setting(&text, "PROGRAM=")])
            .status()
            .expect("the program kill");

        assert!(sent.success(), "{text:?}");
    }

    fn start(mut script: Command, program: &str) -> Self {
        let command = format!("ulimit -n 256; stty -g | sed s/^/BEFORE=/; {program}; echo EXIT=$?; stty -g | sed s/^/AFTER=/");

        let mut script = script
            .args(["--quiet", "--command", &command, "/dev/null"])
            .env("SHELL", "/bin/sh")
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .spawn()
            .expect("the program script of util-linux, it opens the terminal");

        let keys = script.stdin.take().expect("the keyboard of the terminal");
        let mut screen = script.stdout.take().expect("the screen of the terminal");
        let (sender, output) = channel();

        std::thread::spawn(move || {
            let mut chunk = [0u8; 4096];
            while let Ok(count) = screen.read(&mut chunk) {
                if count == 0 || sender.send(chunk[..count].to_vec()).is_err() {
                    return;
                }
            }
        });

        Self {
            script,
            keys,
            output,
            seen: Vec::new(),
        }
    }

    fn press(&mut self, keys: &str) {
        self.keys
            .write_all(keys.as_bytes())
            .and_then(|()| self.keys.flush())
            .expect("a pressed key");
    }

    fn frame(&mut self, number: usize) -> Screen {
        let deadline = Instant::now() + PATIENCE;

        loop {
            if let Some(frame) = frames(&self.text()).get(number - 1) {
                return frame.clone();
            }

            self.receive(deadline, &format!("frame {number}"));
        }
    }

    fn shows(&mut self, wanted: &str, holds: impl Fn(&Screen) -> bool) -> Screen {
        self.shows_since(wanted, |text| Some(text), holds)
    }

    fn shows_on_the_second_screen(&mut self, number: u16, text: &str) -> Screen {
        self.shows_since(
            &format!("{text:?} in row {number} of the second screen"),
            |text| text.splitn(3, ENTER_SCREEN).nth(2),
            |frame| row(frame, number) == text,
        )
    }

    fn shows_since(
        &mut self,
        wanted: &str,
        start: impl Fn(&str) -> Option<&str>,
        holds: impl Fn(&Screen) -> bool,
    ) -> Screen {
        let deadline = Instant::now() + PATIENCE;

        loop {
            let newest = start(&self.text()).and_then(|text| frames(text).pop());

            if let Some(frame) = newest.filter(|frame| holds(frame)) {
                return frame;
            }

            self.receive(deadline, wanted);
        }
    }

    fn shows_row(&mut self, number: u16, text: &str) -> Screen {
        self.shows(&format!("{text:?} in row {number}"), |frame| row(frame, number) == text.trim_end())
    }

    fn close(mut self) -> Closed {
        let deadline = Instant::now() + PATIENCE;

        while !self.text().contains("AFTER=") {
            self.receive(deadline, "the end of the scenario");
        }

        while self.receives_more(deadline, "the end of the terminal") {}

        Closed { text: self.text() }
    }

    fn receive(&mut self, deadline: Instant, wanted: &str) {
        assert!(self.receives_more(deadline, wanted), "the terminal ended before {wanted}: {:?}", self.text());
    }

    fn receives_more(&mut self, deadline: Instant, wanted: &str) -> bool {
        let left = deadline.saturating_duration_since(Instant::now());

        match self.output.recv_timeout(left) {
            Ok(chunk) => {
                self.seen.extend(chunk);

                true
            }
            Err(RecvTimeoutError::Disconnected) => false,
            Err(RecvTimeoutError::Timeout) => panic!("{wanted} is missing after {PATIENCE:?}: {:?}", self.text()),
        }
    }
}

impl Drop for Terminal {
    fn drop(&mut self) {
        let _ = self.script.kill();
        let _ = self.script.wait();
    }
}

impl Closed {
    fn frames(&self) -> usize {
        frames(&self.text).len()
    }

    fn setting(&self, name: &str) -> &str {
        setting(&self.text, name)
    }

    fn assert_restored(&self) {
        self.assert_restored_after(1);
    }

    fn assert_restored_after(&self, screens: usize) {
        assert_eq!(self.setting("BEFORE="), self.setting("AFTER="));

        for code in [ENTER_SCREEN, LEAVE_SCREEN, CUT_LONG_LINES, WRAP_LONG_LINES] {
            assert_eq!(self.text.matches(code).count(), screens, "{code:?} in {:?}", self.text);
        }

        assert!(self.text.rfind(LEAVE_SCREEN) > self.text.rfind(ENTER_SCREEN), "{:?}", self.text);
        assert!(self.text.rfind(SHOWN_CURSOR) > self.text.rfind("\u{1b}[?25l"), "{:?}", self.text);
    }

    fn printed_after_the_screen(&self) -> String {
        let (_, after) = self.text.rsplit_once(LEAVE_SCREEN).expect("a closed screen");
        let (printed, _) = after.split_once("EXIT=").expect("the end of the program");

        printed.replace("\r\n", "\n")
    }

    fn assert_outcome(&self, outcome: &str) {
        let printed = format!("OUTCOME={outcome}\r\n");
        assert!(self.text.contains(&printed), "{:?}", self.text);
    }

    fn assert_exit(&self, code: i32) {
        assert_eq!(self.setting("EXIT="), code.to_string(), "{:?}", self.text);
    }
}

fn setting<'a>(text: &'a str, name: &str) -> &'a str {
    text.split(name)
        .nth(1)
        .and_then(|rest| rest.lines().next())
        .map(str::trim)
        .expect("a setting that the shell prints")
}

fn empty_home(name: &str) -> PathBuf {
    let home = Path::new(env!("CARGO_TARGET_TMPDIR")).join(name);
    let _ = std::fs::remove_dir_all(&home);
    std::fs::create_dir_all(home.join("boards")).expect("an empty home directory");

    home
}

fn home_with_an_editor(name: &str, script: &str) -> PathBuf {
    let home = empty_home(name);
    let editor = home.join("editor");
    std::fs::write(&editor, format!("#!/bin/sh\n{script}\n")).expect("an editor");
    std::fs::set_permissions(&editor, PermissionsExt::from_mode(0o755)).expect("an editor that runs");
    std::fs::write(home.join("boards/notes.txt"), "old\n").expect("a file with notes");

    home
}

fn frames(text: &str) -> Vec<Screen> {
    let mut frames = Vec::new();
    let mut pieces = text.split('\u{1b}');
    let mut screen = Screen {
        cells: BTreeMap::new(),
        place: (1, 1),
        look: PLAIN,
        shows_the_cursor: true,
    };
    screen.write(pieces.next().unwrap_or_default());

    for piece in pieces {
        let end = piece.find(|letter: char| letter.is_ascii_alphabetic()).map_or(piece.len(), |at| at + 1);
        let (code, letters) = piece.split_at(end);

        screen.obey(code);
        screen.write(letters);

        if code == END_OF_A_FRAME {
            frames.push(screen.clone());
        }
    }

    frames
}

fn numbers_of(code: &str) -> impl Iterator<Item = u16> + '_ {
    code.split(|letter: char| !letter.is_ascii_digit())
        .filter(|number| !number.is_empty())
        .filter_map(|number| number.parse().ok())
}

impl Screen {
    fn obey(&mut self, code: &str) {
        match code {
            "[?1049h" | "[2J" => self.cells.clear(),
            "[J" => self.cells.retain(|place, _| *place < self.place),
            "[?25h" => self.shows_the_cursor = true,
            "[?25l" => self.shows_the_cursor = false,
            _ if code.ends_with('H') => {
                let mut numbers = numbers_of(code);
                self.place = (numbers.next().unwrap_or(1), numbers.next().unwrap_or(1));
            }
            _ if code.ends_with('m') => self.look = self.look.after(code),
            _ => {}
        }
    }

    fn write(&mut self, letters: &str) {
        for letter in letters.chars() {
            let (row, column) = self.place;

            self.place = match letter {
                '\r' => (row, 1),
                '\n' => (row + 1, column),
                _ if letter.is_control() => (row, column),
                _ => {
                    self.cells.insert((row, column), (letter.to_string(), self.look));

                    if letter < '\u{2e80}' {
                        (row, column + 1)
                    } else {
                        self.cells.insert((row, column + 1), (String::new(), self.look));
                        (row, column + 2)
                    }
                }
            };
        }
    }

    fn cursor(&self) -> Option<(u16, u16)> {
        self.shows_the_cursor.then_some(self.place)
    }
}

impl Look {
    fn after(self, code: &str) -> Self {
        let mut look = self;
        let mut numbers = numbers_of(code);

        while let Some(number) = numbers.next() {
            look = match number {
                0 => PLAIN,
                1 => Look { is_strong: true, ..look },
                2 => Look { is_quiet: true, ..look },
                22 => Look { color: look.color, ..PLAIN },
                38 => Look {
                    color: numbers.nth(1).and_then(|color| u8::try_from(color).ok()),
                    ..look
                },
                39 => Look { color: None, ..look },
                _ => look,
            };
        }

        look
    }
}

fn row(frame: &Screen, number: u16) -> String {
    let mut row = String::new();
    let mut column = 1;

    for ((_, at), (letters, _)) in frame.cells.range((number, 1)..(number + 1, 0)) {
        row.push_str(&" ".repeat(usize::from(at - column)));
        row.push_str(letters);
        column = at + 1;
    }

    row.trim_end().to_string()
}

fn look(frame: &Screen, number: u16, column: u16) -> Look {
    frame.cells.get(&(number, column)).map_or(PLAIN, |(_, look)| *look)
}

enum Behavior {
    RefuseKeys,
    PanicOnKeys,
    ExhaustFileDescriptors,
    EndBeforeTheFirstFrame,
    SelectAMissingLine,
}

struct Misbehaving {
    behavior: Behavior,
    open_files: Mutex<Vec<File>>,
}

fn empty_step(state: BoardState) -> Step {
    Step {
        frame: Frame {
            lines: Vec::new(),
            selected: 0,
            keys: Vec::new(),
            input: None,
        },
        state,
        ends: false,
        edits: None,
        applies: None,
    }
}

impl BoardController for Misbehaving {
    fn begin(&self, _: Start) -> Result<Step, ControllerError> {
        if matches!(self.behavior, Behavior::ExhaustFileDescriptors) {
            let mut open_files = self.open_files.lock().expect("the open files");
            while let Ok(file) = File::open("/dev/null") {
                open_files.push(file);
            }
        }

        let mut step = empty_step(BoardState {
            is_typing: false,
            message: Part {
                text: String::new(),
                style: Style::Plain,
            },
            rows: Vec::new(),
            title: String::new(),
        });
        step.frame.selected = i64::from(matches!(self.behavior, Behavior::SelectAMissingLine));
        step.ends = matches!(self.behavior, Behavior::EndBeforeTheFirstFrame);

        Ok(step)
    }

    fn enter(&self, input: Typed) -> Result<Step, ControllerError> {
        Ok(empty_step(input.state))
    }

    fn press(&self, input: KeyPress) -> Result<Step, ControllerError> {
        match self.behavior {
            Behavior::RefuseKeys => Err(ControllerError::board_is_too_small()),
            Behavior::PanicOnKeys => panic!("the controller exploded"),
            _ => Ok(empty_step(input.state)),
        }
    }

    fn tick(&self, input: Tick) -> Result<Step, ControllerError> {
        Ok(empty_step(input.state))
    }
}

fn misbehaving(behavior: Behavior) -> Arc<dyn BoardController> {
    Arc::new(Misbehaving {
        behavior,
        open_files: Mutex::new(Vec::new()),
    })
}

fn board() -> Arc<dyn BoardController> {
    let board_dir = PathBuf::from("/a directory that does not exist");
    let reads = Arc::new(BoardReadsSystem::new(BoardSettings { board_dir }));

    Arc::new(BoardControllerWithPorts::new(BoardControllerPorts { reads }))
}

fn driver_with(config: TuiDriverConfig, board_controller: Arc<dyn BoardController>) -> TuiDriver {
    let absent = |what: &str| format!("this scenario has no {what}");

    TuiDriver::new(TuiDriverParts {
        config,
        open_the_editor: Box::new(move |_, _| Err(absent("editor"))),
        review_the_changes: Box::new(move |_| Err(absent("review"))),
        apply_the_changes: Box::new(move |_, _| Err(absent("changes"))),
        board_controller,
        start: Start {
            rows: Vec::new(),
            title: "first board".to_string(),
        },
    })
}

async fn play(tick_ms: i64, controller: Arc<dyn BoardController>) -> Result<(), TuiDriverError> {
    let mut driver = driver_with(TuiDriverConfig { tick_ms }, controller);
    driver.bind().await?;
    driver.announce()?;
    driver.serve().await
}

async fn bind_and_drop() -> Result<(), TuiDriverError> {
    let mut driver = driver_with(TuiDriverConfig::default(), board());
    driver.bind().await
}

fn error_chain(error: &dyn std::error::Error) -> String {
    match error.source() {
        Some(source) => format!("{error}: {}", error_chain(source)),
        None => error.to_string(),
    }
}

fn listens_for_a_new_window_size() -> bool {
    const SIGWINCH: u32 = 28;

    let status = std::fs::read_to_string("/proc/self/status").expect("the state of this program");
    let caught = status
        .lines()
        .find_map(|line| line.strip_prefix("SigCgt:"))
        .expect("the signals that this program catches");

    u64::from_str_radix(caught.trim(), 16).expect("a hexadecimal number") & (1 << (SIGWINCH - 1)) != 0
}

fn state_of(program: &Path) -> String {
    ["status", "wchan", "syscall"]
        .map(|name| match std::fs::read_to_string(program.join(name)) {
            Ok(text) => format!("{name}: {text}"),
            Err(error) => format!("{name}: {error}"),
        })
        .join("\n")
}

#[tokio::test]
#[ignore = "the other tests start this one inside a terminal of its own"]
async fn a_scenario_inside_the_terminal() {
    let scenario = std::env::var(SCENARIO).expect("the name of a scenario");

    let outcome = match scenario.as_str() {
        "board" => play(NO_TICK, board()).await,
        "refused key" => play(NO_TICK, misbehaving(Behavior::RefuseKeys)).await,
        "panic" => play(NO_TICK, misbehaving(Behavior::PanicOnKeys)).await,
        "missing line" => play(NO_TICK, misbehaving(Behavior::SelectAMissingLine)).await,
        "unreadable keyboard" => play(NO_TICK, misbehaving(Behavior::ExhaustFileDescriptors)).await,
        "end before the first frame" => {
            let outcome = play(NO_TICK, misbehaving(Behavior::EndBeforeTheFirstFrame)).await;
            println!("\nLISTENS={}", listens_for_a_new_window_size());

            outcome
        }
        "drop" => bind_and_drop().await,
        unknown => panic!("no scenario is named {unknown:?}"),
    };

    match outcome {
        Ok(()) => println!("\nOUTCOME=clean exit"),
        Err(TuiDriverError::Join { .. }) => println!("\nOUTCOME=join error"),
        Err(error) => println!("\nOUTCOME={}", error_chain(&error)),
    }
}

#[test]
fn the_loop_draws_the_first_frame_moves_on_l_and_stops_on_q() {
    let mut terminal = Terminal::open("board");

    assert_eq!(row(&terminal.frame(1), 1), "@");
    terminal.press("l");
    let moved = terminal.frame(2);
    terminal.press("q");
    let closed = terminal.close();

    assert_eq!(row(&moved, 1), " @");
    assert_eq!(row(&moved, STATUS_ROW), "@ at 1,0");
    assert_eq!(closed.frames(), 2);
    closed.assert_outcome("clean exit");
    closed.assert_restored();
}

#[test]
fn a_test_that_fails_early_leaves_no_program_behind() {
    let mut terminal = program(&empty_home("a_test_that_fails_early")).open();
    terminal.frame(1);
    let text = terminal.text();
    let program = Path::new("/proc").join(setting(&text, "PROGRAM="));

    assert!(program.exists(), "{text:?}");
    drop(terminal);

    let deadline = Instant::now() + PATIENCE;
    while program.exists() {
        assert!(
            Instant::now() < deadline,
            "{program:?} still runs without its terminal\n{}",
            state_of(&program)
        );
        std::thread::sleep(Duration::from_millis(10));
    }
}

#[test]
fn each_style_has_its_look_and_the_colors_follow_the_meaning() {
    let mut terminal = program(&empty_home("styles")).open();
    let first = terminal.shows_row(1, "@           ");

    assert_eq!(row(&first, STATUS_ROW), "@ at 0,0");
    assert_eq!(row(&first, 9), "title first board");
    assert_eq!(look(&first, 1, 1), STRONG);
    assert_eq!([1, 8].map(|column| look(&first, STATUS_ROW, column)), [QUIET; 2]);
    assert_eq!([5, 7, 17].map(|column| look(&first, 9, column)), [QUIET, PLAIN, PLAIN]);

    terminal.press("a");
    let good = terminal.shows_row(MESSAGE_ROW, "you act");
    terminal.press(" ");
    let warning = terminal.shows_row(MESSAGE_ROW, "the turn ends");
    terminal.press("e");
    let bad = terminal.shows_row(1, "Cannot edit the file");
    terminal.press("\r");
    terminal.shows_row(MESSAGE_ROW, "the turn ends");
    terminal.press("q");
    terminal.close().assert_exit(0);

    assert_eq!(look(&good, MESSAGE_ROW, 1), GREEN);
    assert_eq!(look(&warning, MESSAGE_ROW, 1), YELLOW);
    assert_eq!(look(&bad, 1, 1), RED);
}

#[test]
fn the_variable_no_color_removes_every_color_and_an_empty_one_removes_none() {
    for (value, has_colors) in [("1", false), ("", true)] {
        let mut terminal = Program {
            variables: &[("NO_COLOR", value)],
            ..program(&empty_home(&format!("no_color_{value}")))
        }
        .open();

        terminal.shows_row(1, "@           ");
        terminal.press("a");
        terminal.shows_row(MESSAGE_ROW, "you act");
        terminal.press("q");

        let closed = terminal.close();
        assert_eq!(closed.text.contains(ANY_COLOR), has_colors, "{:?}", closed.text);
        assert!(closed.text.contains(BOLD), "{:?}", closed.text);
    }
}

fn a_board_of_40_rows_in_a_window_of_8(home: &str) -> Terminal {
    let home = empty_home(home);
    let rows: Vec<String> = (0..40).map(|number| format!(".{number}")).collect();
    std::fs::write(home.join("boards/first.txt"), rows.join("\n")).expect("a long board");

    Program {
        size: Some((90, 8)),
        ..program(&home)
    }
    .open()
}

#[test]
fn a_list_that_is_longer_than_the_window_shows_the_selected_line_at_its_start_in_its_middle_and_at_its_end() {
    let mut terminal = a_board_of_40_rows_in_a_window_of_8("a_long_list");

    let start = terminal.shows_row(8, &format!("{KEYS}line 1 of 43"));
    terminal.press(&DOWN.repeat(20));
    let middle = terminal.shows_row(8, &format!("{KEYS}line 21 of 43"));
    terminal.press(&DOWN.repeat(19));
    terminal.shows_row(8, &format!("{KEYS}line 40 of 43"));
    terminal.press("\r");
    let end = terminal.shows_row(8, "enter keep   esc back   line 42 of 43");
    terminal.press(CONTROL_C);
    terminal.close().assert_restored();

    assert_eq!([1, 2, 7].map(|number| row(&start, number)), ["@0", ".1", ".6"]);
    assert_eq!([1, 4, 5, 7].map(|number| row(&middle, number)), [" 17", "@20", ".21", ".23"]);
    assert_eq!([4, 5, 6, 7].map(|number| row(&end, number)), ["@39", "@ at 0,39", ">", "title first board"]);
    assert_eq!(end.cursor(), Some((6, 3)));
}

#[test]
fn the_screen_scrolls_so_that_the_selected_line_is_always_visible() {
    let mut terminal = a_board_of_40_rows_in_a_window_of_8("a_long_board");
    terminal.shows_row(1, "@0");

    for number in 1..40 {
        terminal.press(DOWN);
        let frame = terminal.shows(&format!("line {} of 43", number + 1), |frame| {
            row(frame, 8) == format!("{KEYS}line {} of 43", number + 1)
        });

        assert!((1..=7).any(|at| row(&frame, at).starts_with('@')), "{number}: {frame:?}");
    }

    for _ in 1..40 {
        terminal.press("k");
    }

    terminal.shows_row(1, "@0");
    terminal.press("q");
    terminal.close().assert_restored();
}

#[test]
fn a_line_that_is_wider_than_the_terminal_is_cut_and_the_next_line_stays_in_its_row() {
    let home = empty_home("a_wide_board");
    let wide = "0123456789".repeat(5);
    std::fs::write(home.join("boards/first.txt"), format!("@{wide}\n.short\n\ta\u{1b}[31mb\n")).expect("a wide board");

    let mut terminal = Program {
        size: Some((20, 10)),
        ..program(&home)
    }
    .open();
    let frame = terminal.shows_row(1, &format!("@{}", &wide[..19]));

    assert_eq!(row(&frame, 2), ".short");
    assert_eq!(row(&frame, 3), "    a\\u{1b}[31mb");
    assert_eq!(row(&frame, 10), KEYS[..20]);
    terminal.press("q");
    terminal.close().assert_restored();
}

#[test]
fn a_line_with_wide_characters_is_cut_at_the_last_column_and_never_in_the_middle_of_a_character() {
    let home = empty_home("wide_characters");
    std::fs::write(home.join("boards/first.txt"), "@日本日本日本日本\n日本日本日本日本\n.short\n").expect("a board");

    let mut terminal = Program {
        size: Some((10, 10)),
        ..program(&home)
    }
    .open();
    let frame = terminal.shows_row(3, ".short");
    terminal.press("q");
    terminal.close().assert_restored();

    assert_eq!(row(&frame, 1), "@日本日本");
    assert_eq!(row(&frame, 2), "日本日本日");
}

#[test]
fn the_keys_of_the_frame_stand_in_the_last_line_and_follow_the_screen() {
    let mut terminal = program(&empty_home("keys")).open();

    terminal.shows_row(LAST_ROW, KEYS);
    terminal.press("\r");
    let typing = terminal.shows_row(LAST_ROW, "enter keep   esc back   ");
    terminal.press(ESCAPE);
    terminal.shows_row(LAST_ROW, KEYS);
    terminal.press("q");
    terminal.close().assert_exit(0);

    assert_eq!([1, 5, 7, 10].map(|column| look(&typing, LAST_ROW, column)), [STRONG, STRONG, QUIET, QUIET]);
}

#[test]
fn a_new_window_size_draws_the_frame_again_without_the_controller() {
    let mut terminal = Terminal::open("board");

    terminal.shows_row(LAST_ROW, KEYS);
    terminal.resize(20, 5);
    let small = terminal.shows("a small screen", |frame| row(frame, 5) == KEYS[..20]);
    terminal.resize(1, 1);
    let smallest = terminal.shows("the smallest screen", |frame| row(frame, 1) == "@" && row(frame, 2).is_empty());
    terminal.resize(80, 24);
    let large = terminal.shows_row(LAST_ROW, KEYS);
    terminal.press("q");
    terminal.close().assert_restored();

    assert_eq!(row(&small, 1), "@");
    assert_eq!(row(&smallest, 1), "@");
    assert_eq!(row(&large, STATUS_ROW), "@ at 0,0");
}

#[test]
fn the_driver_listens_for_a_new_window_size_before_the_first_frame() {
    let closed = Terminal::open("end before the first frame").close();

    assert_eq!(closed.frames(), 0);
    assert_eq!(closed.setting("LISTENS="), "true");
    closed.assert_outcome("clean exit");
}

#[test]
fn the_program_reads_its_first_board_from_a_file() {
    let home = empty_home("a_first_board");
    std::fs::write(home.join("boards/first.txt"), "............\n.....@......\n").expect("a board");

    let mut terminal = program(&home).open();
    let first = terminal.shows_row(2, ".....@......");
    terminal.press("l");
    terminal.shows_row(2, "..... @.....");
    terminal.press("q");
    let closed = terminal.close();

    assert_eq!(row(&first, 1), "............");
    assert_eq!(row(&first, 3), "@ at 5,1");
    closed.assert_exit(0);
    closed.assert_restored();
}

#[test]
fn the_flags_of_the_command_fill_the_first_frame() {
    let home = empty_home("flags");
    std::fs::write(home.join("boards/first.txt"), "the board of the file\n").expect("a board");

    let mut terminal = Program {
        flags: "--rows=.. --rows=.@ --title=small",
        ..program(&home)
    }
    .open();
    let frame = terminal.shows_row(2, ".@");
    terminal.press("q");
    terminal.close().assert_exit(0);

    assert_eq!(row(&frame, 1), "..");
    assert_eq!(row(&frame, 5), "title small");
}

fn without_a_terminal(home: &Path, words: &[&str], typed: &str) -> Output {
    let mut child = Command::new(PROGRAM)
        .arg("setup")
        .args(words)
        .env_clear()
        .env("HOME", home)
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .expect("the program");
    child
        .stdin
        .take()
        .expect("the input of the program")
        .write_all(typed.as_bytes())
        .expect("a typed answer");

    child.wait_with_output().expect("the end of the program")
}

fn list_of(home: &Path, change: &str) -> String {
    let boards = home.join("boards");

    format!("Save the first board\n{change} {}/first.txt\n", boards.display())
}

#[test]
fn the_command_without_a_terminal_asks_on_the_command_line_as_before() {
    let home = empty_home("no_terminal");
    let list = list_of(&home, "create") + "  + @.\n";

    let refused = without_a_terminal(&home, &["--rows=@."], "");
    assert_eq!(refused.status.code(), Some(1));
    assert_eq!(String::from_utf8_lossy(&refused.stdout), format!("{list}Perform this change? [y/N] "));
    assert!(!home.join("boards/first.txt").exists());

    let done = without_a_terminal(&home, &["--rows=@."], "y\n");
    assert_eq!(done.status.code(), Some(0), "{done:?}");
    assert_eq!(String::from_utf8_lossy(&done.stdout), format!("{list}Perform this change? [y/N] Done\n"));
    assert_eq!(std::fs::read_to_string(home.join("boards/first.txt")).expect("a board"), "@.\n");
}

#[test]
fn the_flag_force_runs_the_command_in_a_terminal_without_a_screen() {
    let home = empty_home("force");
    let closed = Program {
        flags: "--force --rows=@.",
        ..program(&home)
    }
    .open()
    .close();

    assert!(!closed.text.contains(ENTER_SCREEN), "{:?}", closed.text);
    assert_eq!(std::fs::read_to_string(home.join("boards/first.txt")).expect("a board"), "@.\n");
    closed.assert_exit(0);
}

#[test]
fn a_termination_signal_ends_the_program_at_once_and_restores_the_terminal() {
    let mut terminal = program(&empty_home("a_termination_signal")).open();
    terminal.frame(1);
    let sent = Instant::now();
    terminal.terminate_the_program();
    let closed = terminal.close();

    assert!(sent.elapsed() < Duration::from_secs(4), "{:?}", sent.elapsed());
    closed.assert_exit(0);
    closed.assert_restored();
}

#[test]
fn an_error_of_a_port_restores_the_terminal_and_names_the_file() {
    let home = empty_home("a_directory_as_first_board");
    std::fs::create_dir(home.join("boards/first.txt")).expect("a directory");

    let closed = program(&home).open().close();
    let printed = closed.printed_after_the_screen();

    assert!(printed.contains("running the controller on the start: "), "{printed:?}");
    assert!(printed.contains("boards/first.txt is a directory"), "{printed:?}");
    closed.assert_exit(1);
    closed.assert_restored();
}

#[test]
fn a_tick_with_no_key_redraws_through_the_controller() {
    let mut terminal = program(&empty_home("ticks")).open();

    assert_eq!(row(&terminal.frame(3), 1), "@");
    terminal.press("q");

    terminal.close().assert_exit(0);
}

#[test]
fn an_arrow_key_moves_like_its_vi_letter() {
    let mut terminal = Terminal::open("board");

    terminal.frame(1);
    terminal.press(DOWN);
    let by_arrow = terminal.frame(2);
    terminal.press("j");
    let by_letter = terminal.frame(3);
    terminal.press("q");
    terminal.close();

    assert_eq!(row(&by_arrow, STATUS_ROW), "@ at 0,1");
    assert_eq!(row(&by_letter, STATUS_ROW), "@ at 0,2");
}

#[test]
fn a_typed_text_stands_in_the_selected_line_and_enter_hands_it_to_the_controller() {
    let mut terminal = Terminal::open("board");

    let playing = terminal.frame(1);
    terminal.press("\r");
    let opened = terminal.frame(2);
    terminal.press("q");
    let typed = terminal.frame(3);
    terminal.press("l");
    let more = terminal.frame(4);
    terminal.press("\r");
    let entered = terminal.frame(5);
    terminal.press("q");
    terminal.close().assert_outcome("clean exit");

    assert_eq!(playing.cursor(), None);
    assert_eq!(row(&opened, MESSAGE_ROW), ">");
    assert_eq!(opened.cursor(), Some((MESSAGE_ROW, 3)));
    assert_eq!(row(&typed, MESSAGE_ROW), "> q");
    assert_eq!(typed.cursor(), Some((MESSAGE_ROW, 4)), "the cursor stands after the text");
    assert_eq!(row(&more, MESSAGE_ROW), "> ql");
    assert_eq!(row(&more, STATUS_ROW), "@ at 0,0");
    assert_eq!(row(&entered, MESSAGE_ROW), "ql");
    assert_eq!(entered.cursor(), None);
}

#[test]
fn a_typed_text_that_is_wider_than_the_terminal_shows_its_end() {
    let mut terminal = Program {
        size: Some((12, 12)),
        ..program(&empty_home("a_wide_text"))
    }
    .open();

    terminal.shows_row(1, "@           ");
    terminal.press("\r");
    terminal.shows_row(MESSAGE_ROW, "> ");
    terminal.press("0123456789abcdef");
    let typed = terminal.shows_row(MESSAGE_ROW, "> 789abcdef");
    terminal.press("\r");
    terminal.shows_row(MESSAGE_ROW, "0123456789ab");
    terminal.press("q");
    terminal.close().assert_restored();

    assert_eq!(typed.cursor(), Some((MESSAGE_ROW, 12)));
}

#[test]
fn a_typed_text_with_wide_characters_shows_its_end_and_keeps_the_cursor_in_the_window() {
    let mut terminal = Program {
        size: Some((12, 12)),
        ..program(&empty_home("typed_wide_characters"))
    }
    .open();

    terminal.shows_row(1, "@");
    terminal.press("\r");
    terminal.shows_row(MESSAGE_ROW, ">");
    terminal.press("日本");
    let short = terminal.shows_row(MESSAGE_ROW, "> 日本");
    terminal.press("日本日本日語");
    let long = terminal.shows_row(MESSAGE_ROW, ">  日本日語");
    terminal.press(CONTROL_C);
    terminal.close().assert_restored();

    assert_eq!(short.cursor(), Some((MESSAGE_ROW, 7)));
    assert_eq!(long.cursor(), Some((MESSAGE_ROW, 12)));
}

#[test]
fn backspace_erases_one_character_and_escape_closes_the_input_without_the_typed_text() {
    let mut terminal = Terminal::open("board");

    terminal.frame(1);
    terminal.press("a");
    terminal.frame(2);
    terminal.press("\r");
    terminal.frame(3);
    terminal.press("a");
    let typed = terminal.frame(4);
    terminal.press("\u{7f}");
    let erased = terminal.frame(5);
    terminal.press("b");
    terminal.frame(6);
    terminal.press(ESCAPE);
    let escaped = terminal.frame(7);
    terminal.press("\r");
    let opened = terminal.frame(8);
    terminal.press(ESCAPE);
    terminal.frame(9);
    terminal.press("q");
    terminal.close().assert_outcome("clean exit");

    assert_eq!(row(&typed, MESSAGE_ROW), "> a");
    assert_eq!(row(&erased, MESSAGE_ROW), ">");
    assert_eq!(row(&escaped, MESSAGE_ROW), "you act");
    assert_eq!(escaped.cursor(), None);
    assert_eq!(row(&opened, MESSAGE_ROW), ">");
}

#[test]
fn ticks_in_the_middle_of_the_typing_keep_the_typed_characters() {
    let mut terminal = program(&empty_home("ticks_while_typing")).open();

    terminal.shows_row(1, "@           ");
    terminal.press("\r");
    terminal.shows_row(MESSAGE_ROW, "> ");
    terminal.press("ab");
    terminal.shows_row(MESSAGE_ROW, "> ab");
    let drawn = frames(&terminal.text()).len();
    let after_some_ticks = terminal.frame(drawn + 3);
    terminal.press("c");
    terminal.shows_row(MESSAGE_ROW, "> abc");
    terminal.press("\r");
    terminal.shows_row(MESSAGE_ROW, "abc");
    terminal.press("q");
    terminal.close().assert_exit(0);

    assert_eq!(row(&after_some_ticks, MESSAGE_ROW), "> ab");
}

#[test]
fn a_key_that_leaves_the_input_alone_keeps_the_typed_characters() {
    let mut terminal = Terminal::open("board");

    terminal.frame(1);
    terminal.press("\r");
    terminal.frame(2);
    terminal.press("a");
    terminal.frame(3);
    terminal.press(DOWN);
    let moved = terminal.frame(4);
    terminal.press(CONTROL_C);
    terminal.close().assert_outcome("clean exit");

    assert_eq!(row(&moved, STATUS_ROW), "@ at 0,1");
    assert_eq!(row(&moved, MESSAGE_ROW), "> a");
}

#[test]
fn an_unbound_key_draws_nothing() {
    let mut terminal = Terminal::open("board");

    terminal.frame(1);
    terminal.press("z\u{1}q");

    assert_eq!(terminal.close().frames(), 1);
}

#[test]
fn a_step_opens_its_file_in_the_editor_of_the_user_and_the_screen_comes_back() {
    let home = home_with_an_editor("an_editor", "stty -g | sed s/^/DURING=/; printf '%s\\n' \"$1\" \"$2\" > arguments; echo new > \"$2\"");
    let mut terminal = Program {
        variables: &[("VISUAL", "./editor --wait"), ("EDITOR", "false")],
        ..program(&home)
    }
    .open();

    terminal.shows_row(1, "@           ");
    terminal.press("le");
    terminal.shows_on_the_second_screen(1, " @");
    terminal.press("q");
    let closed = terminal.close();
    let notes = home.join("boards/notes.txt");

    assert_eq!(std::fs::read_to_string(&notes).expect("the notes"), "new\n");
    assert_eq!(
        std::fs::read_to_string(home.join("arguments")).expect("the arguments"),
        format!("--wait\n{}\n", notes.display())
    );
    assert_eq!(closed.setting("DURING="), closed.setting("BEFORE="));
    closed.assert_exit(0);
    closed.assert_restored_after(2);
}

#[test]
fn an_editor_that_fails_or_a_missing_file_is_told_on_the_screen() {
    let failing = home_with_an_editor("a_failing_editor", "exit 3");
    let missing = empty_home("no_notes");
    let not_found = format!("> reading {}/boards/notes.txt: ", missing.display());

    for (home, reason) in [
        (&failing, "> the editor ended with exit status: 3, set VISUAL or EDITOR to choose another editor"),
        (&missing, not_found.as_str()),
    ] {
        let mut terminal = Program {
            size: Some(window_that_shows_a_complete_path_below(home)),
            variables: &[("EDITOR", "./editor")],
            ..program(home)
        }
        .open();

        terminal.shows_row(1, "@           ");
        terminal.press("e");
        let told = terminal.shows_row(1, "Cannot edit the file");
        terminal.press("\r");
        terminal.shows_row(1, "@           ");
        terminal.press("q");

        assert!(row(&told, 3).starts_with(reason), "{told:?}");
        terminal.close().assert_exit(0);
    }
}

#[test]
fn a_path_that_leaves_its_directory_never_reaches_the_editor() {
    let home = empty_home("a_path_outside");
    std::fs::write(home.join("secret"), "").expect("a file outside of the directory");
    let boards = home.join("boards");
    let editor = EditorOfTheScreen::new(vec![("boardDir", boards.clone())]);

    for path in ["../secret", "/etc/hostname", "", "."] {
        assert_eq!(
            editor.open("boardDir", path),
            Err(format!("{path:?} does not name a file below {}", boards.display()))
        );
    }
}

fn window_that_shows_a_complete_path_below(home: &Path) -> (u16, u16) {
    let columns_beside_the_path = 200;
    let columns = home.as_os_str().len() + columns_beside_the_path;

    (u16::try_from(columns).expect("a path that fits in a window"), LAST_ROW)
}

fn review_of_a_new_board(home: &Path) -> (Terminal, Screen) {
    let mut terminal = Program {
        flags: "--rows=@.",
        size: Some(window_that_shows_a_complete_path_below(home)),
        ..program(home)
    }
    .open();

    terminal.shows_row(1, "@.");
    terminal.press("s");
    let review = terminal.shows_row(1, "Review the changes");

    (terminal, review)
}

fn texts_of(frame: &Screen, rows: std::ops::RangeInclusive<u16>) -> String {
    rows.map(|number| row(frame, number)[2..].to_string() + "\n").collect()
}

#[test]
fn nothing_changes_before_y_and_the_screen_shows_the_list_of_the_command_line() {
    let home = empty_home("no_answer");
    let (mut terminal, review) = review_of_a_new_board(&home);
    let list = list_of(&home, "create") + "  + @.\n";

    assert_eq!(texts_of(&review, 3..=5), list);
    assert_eq!([5, 7, 8].map(|column| look(&review, 5, column)), [GREEN; 3]);
    assert_eq!(row(&review, LAST_ROW), "y apply   ↑↓ move   n back");

    terminal.press("j");
    terminal.shows("the next line of the list", |frame| row(frame, 4).starts_with("> create "));
    terminal.press("n");
    terminal.shows_row(3, "nothing is saved");
    terminal.press("s");
    terminal.shows_row(1, "Review the changes");
    terminal.press(CONTROL_C);
    let closed = terminal.close();

    assert_eq!(std::fs::read_dir(&home).expect("the home directory").count(), 1, "only boards exists");
    assert_eq!(std::fs::read_dir(home.join("boards")).expect("the boards").count(), 0);
    assert_eq!(closed.printed_after_the_screen(), "");
    closed.assert_exit(0);
    closed.assert_restored();
}

#[test]
fn a_key_that_was_pressed_before_the_list_is_visible_never_answers_the_question() {
    let home = empty_home("an_early_answer");
    let mut terminal = Program {
        flags: "--rows=@.",
        ..program(&home)
    }
    .open();

    terminal.shows_row(1, "@.");

    for early in ["sy", "story"] {
        terminal.press(early);
        terminal.shows_row(1, "Review the changes");
        terminal.press("n");
        terminal.shows_row(3, "nothing is saved");
    }

    terminal.press(&format!("sy{CONTROL_C}"));
    let closed = terminal.close();

    assert_eq!(std::fs::read_dir(home.join("boards")).expect("the boards").count(), 0);
    closed.assert_exit(0);
    closed.assert_restored();
}

#[test]
fn y_performs_the_changes_and_the_program_prints_the_list_after_the_screen() {
    let home = empty_home("an_answer");
    let (mut terminal, _) = review_of_a_new_board(&home);

    terminal.press("y");
    let done = terminal.shows_row(1, "Done");
    let list = list_of(&home, "create") + "  + @.\nDone\n";

    assert_eq!(texts_of(&done, 3..=6), list);
    assert_eq!(std::fs::read_to_string(home.join("boards/first.txt")).expect("the board"), "@.\n");

    terminal.press("\r");
    terminal.shows_row(3, "the board is saved");
    terminal.press("ls");
    terminal.shows_row(1, "Review the changes");
    terminal.press("y");
    terminal.shows_row(1, "Done");
    terminal.press("\r");
    terminal.shows_row(1, " @");
    terminal.press("q");
    let closed = terminal.close();
    let second = list_of(&home, "change") + "  - @.\n  +  @\nDone\n";

    assert_eq!(closed.printed_after_the_screen(), list + &second);
    closed.assert_exit(0);
    closed.assert_restored_after(3);
}

#[test]
fn a_failed_change_stands_on_the_screen_and_in_the_printed_list() {
    let home = empty_home("a_failed_change");
    let boards = home.join("boards");
    let (mut terminal, _) = review_of_a_new_board(&home);

    std::fs::set_permissions(&boards, PermissionsExt::from_mode(0o555)).expect("a directory that nobody writes");
    terminal.press("y");
    let failed = terminal.shows_row(1, "The changes failed");
    terminal.press("\r");
    terminal.shows_row(3, "the board is not saved");
    terminal.press("q");
    let closed = terminal.close();
    std::fs::set_permissions(&boards, PermissionsExt::from_mode(0o755)).expect("a directory that can be removed");

    let reason = row(&failed, 3)[2..].to_string();
    assert!(reason.contains("Permission denied"), "{failed:?}");
    assert_eq!(look(&failed, 1, 1), RED);
    assert_eq!(closed.printed_after_the_screen(), list_of(&home, "create") + "  + @.\n" + &reason + "\n");
    assert!(!boards.join("first.txt").exists());
    closed.assert_restored_after(2);
}

#[test]
fn a_list_that_changed_after_the_review_needs_a_second_answer() {
    let home = empty_home("a_new_list");
    let (mut terminal, _) = review_of_a_new_board(&home);
    let file = home.join("boards/first.txt");

    std::fs::write(&file, "the board of another program\n").expect("another board");
    terminal.press("y");
    let review = terminal.shows_row(1, "The list is new. Review the changes again");

    assert_eq!(texts_of(&review, 3..=6), list_of(&home, "change") + "  - the board of another program\n  + @.\n");
    assert_eq!(std::fs::read_to_string(&file).expect("the board"), "the board of another program\n");

    terminal.press("y");
    terminal.shows_row(1, "Done");
    terminal.press(CONTROL_C);
    terminal.close().assert_restored_after(3);
    assert_eq!(std::fs::read_to_string(&file).expect("the board"), "@.\n");
}

#[test]
fn control_c_stops_the_loop_and_restores_the_terminal() {
    let mut terminal = program(&empty_home("control_c")).open();

    terminal.frame(1);
    terminal.press(CONTROL_C);
    let closed = terminal.close();

    closed.assert_exit(0);
    closed.assert_restored();
}

#[test]
fn a_controller_error_restores_the_terminal_and_names_the_key() {
    let mut terminal = Terminal::open("refused key");

    terminal.frame(1);
    terminal.press("l");
    let closed = terminal.close();

    closed.assert_outcome("running the controller on the key of right: the board has no place for the player");
    closed.assert_restored();
}

#[test]
fn a_selected_line_that_the_frame_lacks_is_refused_by_its_number() {
    let closed = Terminal::open("missing line").close();

    closed.assert_outcome("drawing a frame: selected is 1, and the frame has 0 lines, the first line has the number 0");
    closed.assert_restored();
}

#[test]
fn a_keyboard_error_restores_the_terminal_and_comes_back_as_a_read_error() {
    let closed = Terminal::open("unreadable keyboard").close();

    closed.assert_outcome("reading a key within 600000 ms: Failed to initialize input reader");
    closed.assert_restored();
}

#[test]
fn a_panic_inside_the_loop_restores_the_terminal_and_comes_back_as_a_join_error() {
    let mut terminal = Terminal::open("panic");

    terminal.frame(1);
    terminal.press("l");
    let closed = terminal.close();

    closed.assert_outcome("join error");
    closed.assert_restored();
}

#[test]
fn a_driver_bound_and_dropped_without_serve_restores_the_terminal() {
    let closed = Terminal::open("drop").close();

    assert_eq!(closed.frames(), 0);
    closed.assert_outcome("clean exit");
    closed.assert_restored();
}

#[test]
fn a_process_without_a_terminal_fails_bind_with_the_enter_error() {
    let test = std::env::current_exe().expect("the path of this test");
    let output = Command::new("setsid")
        .arg("--wait")
        .arg(test)
        .args(["--exact", CHILD, "--ignored", "--nocapture"])
        .env(SCENARIO, "board")
        .stdin(Stdio::null())
        .output()
        .expect("the program setsid of util-linux, it takes the terminal away");
    let text = String::from_utf8_lossy(&output.stdout);

    assert!(text.contains("OUTCOME=entering the terminal: "), "{text:?}");
    assert!(!text.contains(ENTER_SCREEN), "{text:?}");
}

#[tokio::test]
async fn serving_before_bind_is_refused_by_name() {
    let driver = driver_with(TuiDriverConfig::default(), board());

    assert!(matches!(driver.announce(), Err(TuiDriverError::NotBound)));
    assert!(matches!(driver.serve().await, Err(TuiDriverError::NotBound)));
}

#[tokio::test]
async fn a_tick_of_zero_is_refused_at_bind_naming_the_key() {
    let mut driver = driver_with(TuiDriverConfig { tick_ms: 0 }, board());

    let error = driver.bind().await.expect_err("a refusal");

    assert_eq!(
        error.to_string(),
        "binding the terminal driver: tick_ms is 0, and the smallest value is 1"
    );
}
