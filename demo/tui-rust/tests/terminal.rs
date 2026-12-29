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

use std::fs::File;
use std::io::{Read, Write};
use std::path::{Path, PathBuf};
use std::process::{Child, ChildStdin, Command, Stdio};
use std::sync::mpsc::{channel, Receiver, RecvTimeoutError};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use demo_tui_rust::adapter::board_reads_system::BoardReadsSystem;
use demo_tui_rust::controller::{BoardController, BoardControllerPorts, BoardControllerWithPorts, ControllerError};
use demo_tui_rust::driver::tui::{TuiDriver, TuiDriverConfig, TuiDriverError, TuiDriverParts};
use demo_tui_rust::types::board_ports::BoardSettings;
use demo_tui_rust::types::frame::Frame;
use demo_tui_rust::types::key_press::KeyPress;
use demo_tui_rust::types::line::Line;
use demo_tui_rust::types::step::Step;
use demo_tui_rust::types::tick::Tick;

const CHILD: &str = "a_scenario_inside_the_terminal";
const SCENARIO: &str = "TERMINAL_SCENARIO";
const PATIENCE: Duration = Duration::from_secs(60);
const CLEAR: &str = "\u{1b}[2J";
const CURSOR_STATE: &str = "\u{1b}[?25";
const ENTER_SCREEN: &str = "\u{1b}[?1049h";
const LEAVE_SCREEN: &str = "\u{1b}[?1049l";
const CUT_LONG_LINES: &str = "\u{1b}[?7l";
const WRAP_LONG_LINES: &str = "\u{1b}[?7h";
const NO_TICK: i64 = 600_000;
const STATUS_ROW: u16 = 7;
const MESSAGE_ROW: u16 = 8;
const PROMPT_ROW: u16 = 9;

struct Terminal {
    script: Child,
    keys: ChildStdin,
    output: Receiver<Vec<u8>>,
    seen: Vec<u8>,
}

struct Closed {
    text: String,
}

impl Terminal {
    fn open(scenario: &str) -> Self {
        let test = std::env::current_exe().expect("the path of this test");
        let mut script = Command::new("script");
        script.env(SCENARIO, scenario);

        Self::start(script, &format!("'{}' --exact {CHILD} --ignored --nocapture", test.display()))
    }

    fn open_with_size(columns: u16, lines: u16) -> Self {
        let test = std::env::current_exe().expect("the path of this test");
        let mut script = Command::new("script");
        script.env(SCENARIO, "board");

        Self::start(
            script,
            &format!(
                "echo TERMINAL=$(tty); stty cols {columns} rows {lines}; '{}' --exact {CHILD} --ignored --nocapture",
                test.display()
            ),
        )
    }

    fn resize(&self, columns: u16, lines: u16) {
        let text = String::from_utf8_lossy(&self.seen).into_owned();
        let resized = Command::new("stty")
            .args(["-F", setting(&text, "TERMINAL=")])
            .args(["cols", &columns.to_string(), "rows", &lines.to_string()])
            .status()
            .expect("the program stty");

        assert!(resized.success(), "{text:?}");
    }

    fn open_the_program(home: &Path) -> Self {
        let mut script = Command::new("script");
        script
            .env_clear()
            .env("PATH", "/usr/bin:/bin")
            .env("HOME", home)
            .current_dir(home);

        Self::start(
            script,
            concat!("sh -c 'echo PROGRAM=$$; exec \"", env!("CARGO_BIN_EXE_demo-tui-rust"), "\"'"),
        )
    }

    fn terminate_the_program(&self) {
        let text = String::from_utf8_lossy(&self.seen).into_owned();
        let sent = Command::new("kill")
            .args(["-TERM", setting(&text, "PROGRAM=")])
            .status()
            .expect("the program kill");

        assert!(sent.success(), "{text:?}");
    }

    fn start(mut script: Command, program: &str) -> Self {
        let command = format!(
            "ulimit -n 256; stty -g | sed s/^/BEFORE=/; {program}; echo EXIT=$?; stty -g | sed s/^/AFTER=/"
        );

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

    fn frame(&mut self, number: usize) -> String {
        let deadline = Instant::now() + PATIENCE;

        loop {
            let text = String::from_utf8_lossy(&self.seen).into_owned();
            if let Some(frame) = frames(&text).get(number - 1) {
                return frame.clone();
            }

            self.receive(deadline, &format!("frame {number}"));
        }
    }

    fn close(mut self) -> Closed {
        let deadline = Instant::now() + PATIENCE;

        while !String::from_utf8_lossy(&self.seen).contains("AFTER=") {
            self.receive(deadline, "the end of the scenario");
        }

        while self.receives_more(deadline, "the end of the terminal") {}

        Closed {
            text: String::from_utf8_lossy(&self.seen).into_owned(),
        }
    }

    fn receive(&mut self, deadline: Instant, wanted: &str) {
        assert!(
            self.receives_more(deadline, wanted),
            "the terminal ended before {wanted}: {:?}",
            String::from_utf8_lossy(&self.seen)
        );
    }

    fn receives_more(&mut self, deadline: Instant, wanted: &str) -> bool {
        let left = deadline.saturating_duration_since(Instant::now());

        match self.output.recv_timeout(left) {
            Ok(chunk) => {
                self.seen.extend(chunk);

                true
            }
            Err(RecvTimeoutError::Disconnected) => false,
            Err(RecvTimeoutError::Timeout) => panic!(
                "{wanted} is missing after {PATIENCE:?}: {:?}",
                String::from_utf8_lossy(&self.seen)
            ),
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
        assert_eq!(self.setting("BEFORE="), self.setting("AFTER="));
        assert_eq!(self.text.matches(ENTER_SCREEN).count(), 1, "{:?}", self.text);
        assert_eq!(self.text.matches(LEAVE_SCREEN).count(), 1, "{:?}", self.text);
        assert_eq!(self.text.matches(CUT_LONG_LINES).count(), 1, "{:?}", self.text);
        assert_eq!(self.text.matches(WRAP_LONG_LINES).count(), 1, "{:?}", self.text);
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

fn frames(text: &str) -> Vec<String> {
    text.split(CLEAR)
        .skip(1)
        .filter(|frame| frame.contains(CURSOR_STATE))
        .map(str::to_string)
        .collect()
}

fn row(frame: &str, number: u16) -> String {
    frame
        .split(&format!("\u{1b}[{number};1H"))
        .nth(1)
        .and_then(|rest| rest.split('\u{1b}').next())
        .unwrap_or_default()
        .to_string()
}

fn window(frame: &str, columns: usize, lines: u16) -> Vec<String> {
    (1..=lines)
        .map(|number| {
            let line = row(frame, number);
            let last = line.chars().last().filter(|_| line.chars().count() > columns);

            match last {
                Some(last) => line.chars().take(columns - 1).chain([last]).collect(),
                None => line,
            }
        })
        .collect()
}

enum Behavior {
    RefuseKeys,
    PanicOnKeys,
    ExhaustFileDescriptors,
    EndBeforeTheFirstFrame,
}

struct Misbehaving {
    behavior: Behavior,
    open_files: Mutex<Vec<File>>,
}

fn unchanged(frame: Frame) -> Result<Step, ControllerError> {
    Ok(Step { frame, ends: false })
}

impl BoardController for Misbehaving {
    fn enter(&self, input: Line) -> Result<Step, ControllerError> {
        unchanged(input.frame)
    }

    fn press(&self, input: KeyPress) -> Result<Step, ControllerError> {
        match self.behavior {
            Behavior::RefuseKeys => Err(ControllerError::board_is_too_small()),
            Behavior::PanicOnKeys => panic!("the controller exploded"),
            Behavior::ExhaustFileDescriptors | Behavior::EndBeforeTheFirstFrame => {
                unchanged(input.frame)
            }
        }
    }

    fn tick(&self, input: Tick) -> Result<Step, ControllerError> {
        if matches!(self.behavior, Behavior::ExhaustFileDescriptors) {
            let mut open_files = self.open_files.lock().expect("the open files");
            while let Ok(file) = File::open("/dev/null") {
                open_files.push(file);
            }
        }

        Ok(Step {
            frame: input.frame,
            ends: matches!(self.behavior, Behavior::EndBeforeTheFirstFrame),
        })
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
    TuiDriver::new(TuiDriverParts {
        config,
        board_controller,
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
        "fast tick" => play(20, board()).await,
        "refused key" => play(NO_TICK, misbehaving(Behavior::RefuseKeys)).await,
        "panic" => play(NO_TICK, misbehaving(Behavior::PanicOnKeys)).await,
        "unreadable keyboard" => {
            play(NO_TICK, misbehaving(Behavior::ExhaustFileDescriptors)).await
        }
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

    assert_eq!(row(&terminal.frame(1), 1), "@           ");
    terminal.press("l");
    let moved = terminal.frame(2);
    terminal.press("q");
    let closed = terminal.close();

    assert_eq!(row(&moved, 1), " @          ");
    assert_eq!(row(&moved, STATUS_ROW), "@ at 1,0");
    assert_eq!(closed.frames(), 2);
    closed.assert_outcome("clean exit");
    closed.assert_restored();
}

#[test]
fn a_test_that_fails_early_leaves_no_program_behind() {
    let mut terminal = Terminal::open_the_program(&empty_home("a_test_that_fails_early"));
    terminal.frame(1);
    let text = String::from_utf8_lossy(&terminal.seen).into_owned();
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
fn a_terminal_of_the_announced_size_shows_the_whole_program() {
    let mut terminal = Terminal::open_with_size(12, 9);

    assert_eq!(row(&terminal.frame(1), 1), "@           ");
    terminal.press("q");
    let closed = terminal.close();

    assert!(closed.text.contains("TUI 12x9\r\n"), "{:?}", closed.text);
    closed.assert_outcome("clean exit");
    closed.assert_restored();
}

#[test]
fn a_terminal_that_is_too_small_is_refused_with_the_needed_size() {
    for (columns, lines) in [(12, 8), (11, 9)] {
        let closed = Terminal::open_with_size(columns, lines).close();

        closed.assert_outcome(&format!(
            "binding the terminal driver: the program needs 12 columns and 9 lines, and the terminal has {columns} columns and {lines} lines"
        ));
        assert!(!closed.text.contains(ENTER_SCREEN), "{:?}", closed.text);
    }
}

#[test]
fn the_driver_listens_for_a_new_window_size_before_the_first_frame() {
    let closed = Terminal::open("end before the first frame").close();

    assert_eq!(closed.frames(), 0);
    assert_eq!(closed.setting("LISTENS="), "true");
    closed.assert_outcome("clean exit");
}

#[test]
fn a_window_that_becomes_too_small_shows_the_needed_size_and_comes_back() {
    let mut terminal = Terminal::open_with_size(12, 9);

    terminal.frame(1);
    terminal.resize(11, 9);
    assert_eq!(
        window(&terminal.frame(2), 11, 9),
        [
            "the program",
            "needs 12",
            "columns and",
            "9 lines,",
            "Control C",
            "ends it",
            "",
            "",
            "",
        ]
    );
    terminal.resize(11, 2);
    assert_eq!(window(&terminal.frame(3), 11, 2), ["12x9", ""]);
    terminal.resize(11, 9);
    terminal.frame(4);
    terminal.resize(12, 9);
    assert_eq!(row(&terminal.frame(5), 1), "@           ");
    terminal.press("q");

    terminal.close().assert_restored();
}

#[test]
fn no_key_reaches_the_program_while_the_window_is_too_small() {
    let mut terminal = Terminal::open_with_size(12, 9);

    terminal.frame(1);
    terminal.resize(11, 9);
    terminal.frame(2);
    terminal.press("l\rxq\u{3}");
    let closed = terminal.close();

    assert_eq!(closed.frames(), 2);
    closed.assert_outcome("clean exit");
    closed.assert_restored();
}

#[test]
fn the_program_reads_its_first_board_from_a_file() {
    let home = empty_home("a_first_board");
    std::fs::write(home.join("boards/first.txt"), "............\n.....@......\n").expect("a board");

    let mut terminal = Terminal::open_the_program(&home);
    let first = terminal.frame(1);
    terminal.press("l");
    let moved = terminal.frame(2);
    terminal.press("q");
    let closed = terminal.close();

    assert_eq!(row(&first, 1), "............");
    assert_eq!(row(&first, 2), ".....@......");
    assert_eq!(row(&first, STATUS_ROW), "@ at 5,1");
    assert_eq!(row(&moved, 2), "..... @.....");
    closed.assert_exit(0);
    closed.assert_restored();
}

#[test]
fn the_program_starts_with_an_empty_board_without_the_file() {
    let mut terminal = Terminal::open_the_program(&empty_home("no_first_board"));

    assert_eq!(row(&terminal.frame(1), 1), "@           ");
    terminal.press("q");

    terminal.close().assert_exit(0);
}

#[test]
fn a_termination_signal_ends_the_program_at_once_and_restores_the_terminal() {
    let mut terminal = Terminal::open_the_program(&empty_home("a_termination_signal"));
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

    let closed = Terminal::open_the_program(&home).close();

    assert!(closed.text.contains("running the controller on a tick: "), "{:?}", closed.text);
    assert!(closed.text.contains("boards/first.txt is a directory"), "{:?}", closed.text);
    closed.assert_exit(1);
    closed.assert_restored();
}

#[test]
fn a_tick_with_no_key_redraws_through_the_controller() {
    let mut terminal = Terminal::open("fast tick");

    assert_eq!(row(&terminal.frame(3), 1), "@           ");
    terminal.press("q");

    terminal.close().assert_outcome("clean exit");
}

#[test]
fn an_arrow_key_moves_like_its_vi_letter() {
    let mut terminal = Terminal::open("board");

    terminal.frame(1);
    terminal.press("\u{1b}[B");
    let by_arrow = terminal.frame(2);
    terminal.press("j");
    let by_letter = terminal.frame(3);
    terminal.press("q");
    terminal.close();

    assert_eq!(row(&by_arrow, STATUS_ROW), "@ at 0,1");
    assert_eq!(row(&by_letter, STATUS_ROW), "@ at 0,2");
}

#[test]
fn enter_opens_a_prompt_and_a_second_enter_hands_the_line_to_the_controller() {
    let mut terminal = Terminal::open("board");

    terminal.frame(1);
    terminal.press("\r");
    let opened = terminal.frame(2);
    terminal.press("h");
    let typed = terminal.frame(3);
    terminal.press("\r");
    let entered = terminal.frame(4);
    terminal.press("q");
    terminal.close();

    assert_eq!(row(&opened, PROMPT_ROW), "> ");
    assert!(opened.contains("\u{1b}[?25h"));
    assert_eq!(row(&typed, PROMPT_ROW), "> h");
    assert_eq!(row(&entered, PROMPT_ROW), "");
    assert_eq!(row(&entered, MESSAGE_ROW), "h");
    assert_eq!(row(&entered, STATUS_ROW), "@ at 0,0");
}

#[test]
fn escape_closes_the_prompt_and_backspace_erases_one_character() {
    let mut terminal = Terminal::open("board");

    terminal.frame(1);
    terminal.press("\r");
    terminal.frame(2);
    terminal.press("a");
    let typed = terminal.frame(3);
    terminal.press("\u{7f}");
    let erased = terminal.frame(4);
    terminal.press("\u{1b}");
    let escaped = terminal.frame(5);
    terminal.press("q");
    terminal.close();

    assert_eq!(row(&typed, PROMPT_ROW), "> a");
    assert_eq!(row(&erased, PROMPT_ROW), "> ");
    assert_eq!(row(&escaped, PROMPT_ROW), "");
    assert_eq!(row(&escaped, MESSAGE_ROW), "");
}

#[test]
fn an_unbound_key_draws_nothing() {
    let mut terminal = Terminal::open("board");

    terminal.frame(1);
    terminal.press("zq");

    assert_eq!(terminal.close().frames(), 1);
}

#[test]
fn control_c_stops_the_loop_and_restores_the_terminal() {
    let mut terminal = Terminal::open("board");

    terminal.frame(1);
    terminal.press("\u{3}");
    let closed = terminal.close();

    closed.assert_outcome("clean exit");
    closed.assert_restored();
}

#[test]
fn a_controller_error_restores_the_terminal_and_names_the_key() {
    let mut terminal = Terminal::open("refused key");

    terminal.frame(1);
    terminal.press("l");
    let closed = terminal.close();

    closed.assert_outcome(
        "running the controller on the key of right: the board has no place for the player",
    );
    closed.assert_restored();
}

#[test]
fn a_keyboard_error_restores_the_terminal_and_comes_back_as_a_read_error() {
    let closed = Terminal::open("unreadable keyboard").close();

    closed.assert_outcome(
        "reading a key within 600000 ms: Failed to initialize input reader",
    );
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

    assert!(
        text.contains("OUTCOME=entering the terminal: "),
        "{text:?}"
    );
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
