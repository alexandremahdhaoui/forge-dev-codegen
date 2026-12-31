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

package tuirust

const driverTemplate = `
{{- define "wire" -}}
{{ .Header }}

pub struct Frame {
    pub rows: Vec<String>,
    pub status: String,
    pub message: String,
}

pub struct Step {
    pub frame: Frame,
    pub ends: bool,
}
{{- range .Conversions }}

{{ .Rust }}
{{- end }}
{{ end -}}

{{- define "step" }}
        let step = {{ .Call }}.map_err(running(input))?;

        Ok({{ .Step }})
{{- end -}}

{{- define "driver" -}}
{{ .Header }}

use std::io::{stdout, Write};
use std::sync::Arc;
use std::time::Duration;

use crossterm::event::{self, Event, KeyCode, KeyEvent, KeyEventKind, KeyModifiers};
use crossterm::style::Print;
use crossterm::terminal::{Clear, ClearType, DisableLineWrap, EnableLineWrap, EnterAlternateScreen, LeaveAlternateScreen};
use crossterm::{cursor, execute, queue, terminal};

use crate::controller::{ {{- range .Controllers }}{{ .Trait }}, {{ end }}ControllerError};

mod zz_generated_wire;

use zz_generated_wire::{Frame, Step};

const WIDTH: usize = {{ .Spec.Width }};
const HEIGHT: u16 = {{ .Spec.Height }};
const LINES_OF_STATUS_MESSAGE_AND_PROMPT: u16 = 3;
const NEEDED_HEIGHT: u16 = HEIGHT + LINES_OF_STATUS_MESSAGE_AND_PROMPT;
const TIME_BETWEEN_TWO_LOOKS_AT_THE_STOP: Duration = Duration::from_millis(100);

pub struct TuiDriverConfig {
    pub tick_ms: i64,
}

impl Default for TuiDriverConfig {
    fn default() -> Self {
        Self { tick_ms: {{ .Spec.TickMs }} }
    }
}

#[derive(Debug, thiserror::Error)]
pub enum TuiDriverError {
    #[error("entering the terminal")]
    Enter {
        #[source]
        source: std::io::Error,
    },
    #[error("drawing a frame")]
    Draw {
        #[source]
        source: std::io::Error,
    },
    #[error("leaving the terminal")]
    Leave {
        #[source]
        source: std::io::Error,
    },
    #[error("reading a key within {tick_ms} ms")]
    Read {
        tick_ms: u64,
        #[source]
        source: std::io::Error,
    },
    #[error("running the controller on {input}")]
    Controller {
        input: String,
        #[source]
        source: ControllerError,
    },
    #[error("{place}: {cause}")]
    Value { place: &'static str, cause: String },
    #[error("binding the terminal driver: tick_ms is {tick_ms}, and the smallest value is 1")]
    Tick { tick_ms: i64 },
    #[error("binding the terminal driver: {needs}, and the terminal has {width} columns and {height} lines", needs = needed_size())]
    TooSmall { width: u16, height: u16 },
    #[error("joining the loop of the terminal")]
    Join {
        #[source]
        source: tokio::task::JoinError,
    },
    #[error("using the terminal driver: it is not bound yet")]
    NotBound,
}

enum Input {
    Char(char),
    Enter,
    Backspace,
    Escape,
    Up,
    Down,
    Left,
    Right,
    Interrupt,
    Other,
}

pub struct TuiDriver {
    config: TuiDriverConfig,
{{- range .Controllers }}
    {{ .Ident }}: Arc<dyn {{ .Trait }}>,
{{- end }}
    is_open: bool,
    stop: Option<tokio::sync::watch::Receiver<()>>,
}

pub struct TuiDriverParts {
    pub config: TuiDriverConfig,
{{- range .Controllers }}
    pub {{ .Ident }}: Arc<dyn {{ .Trait }}>,
{{- end }}
}

impl TuiDriver {
    pub fn new(parts: TuiDriverParts) -> Self {
        Self {
            config: parts.config,
{{- range .Controllers }}
            {{ .Ident }}: parts.{{ .Ident }},
{{- end }}
            is_open: false,
            stop: None,
        }
    }

    pub fn stop_with(&mut self, stop: tokio::sync::watch::Receiver<()>) {
        self.stop = Some(stop);
    }

    pub async fn bind(&mut self) -> Result<(), TuiDriverError> {
        if self.config.tick_ms < 1 {
            return Err(TuiDriverError::Tick {
                tick_ms: self.config.tick_ms,
            });
        }

        let (width, height) = terminal::size().map_err(|source| TuiDriverError::Enter { source })?;

        if is_too_small((width, height)) {
            return Err(TuiDriverError::TooSmall { width, height });
        }

        println!("TUI {WIDTH}x{NEEDED_HEIGHT}");

        enter_the_terminal().map_err(|source| TuiDriverError::Enter { source })?;

        self.is_open = true;

        Ok(())
    }

    pub fn announce(&self) -> Result<(), TuiDriverError> {
        if !self.is_open {
            return Err(TuiDriverError::NotBound);
        }

        Ok(())
    }

    pub async fn serve(self) -> Result<(), TuiDriverError> {
        self.announce()?;

        let (mut driver, outcome) = tokio::task::spawn_blocking(move || {
            let outcome = self.run();

            (self, outcome)
        })
        .await
        .map_err(|source| TuiDriverError::Join { source })?;

        driver.is_open = false;

        let left = leave_the_terminal().map_err(|source| TuiDriverError::Leave { source });

        outcome.and(left)
    }

    fn run(&self) -> Result<(), TuiDriverError> {
        let tick_ms = self.config.tick_ms.unsigned_abs();
        let blank = Frame {
            rows: vec![" ".repeat(WIDTH); usize::from(HEIGHT)],
            status: String::new(),
            message: String::new(),
        };

        let mut prompt: Option<String> = None;
        let mut step = self.tick(blank)?;

        listen_for_a_new_window_size().map_err(|source| TuiDriverError::Read { tick_ms, source })?;

        while !step.ends {
            draw(&step.frame, prompt.as_deref()).map_err(|source| TuiDriverError::Draw { source })?;

            step = loop {
                let input = self.read_input(Duration::from_millis(tick_ms)).map_err(|source| TuiDriverError::Read { tick_ms, source })?;
                let size = terminal::size().map_err(|source| TuiDriverError::Read { tick_ms, source })?;

                if is_too_small(size) && !matches!(input, None | Some(Input::Interrupt)) {
                    continue;
                }

                break match (input, &mut prompt) {
                    (Some(Input::Interrupt), _) => return Ok(()),
                    (None, _) => self.tick(step.frame)?,
                    (Some(Input::Enter), Some(text)) => {
                        let text = std::mem::take(text);
                        prompt = None;

                        self.line(step.frame, text)?
                    }
                    (Some(Input::Escape), Some(_)) => {
                        prompt = None;

                        step
                    }
                    (Some(Input::Backspace), Some(text)) => {
                        text.pop();

                        step
                    }
                    (Some(Input::Char(letter)), Some(text)) => {
                        text.push(letter);

                        step
                    }
                    (Some({{ .Prompt }}), None) => {
                        prompt = Some(String::new());

                        step
                    }
                    (Some(input), None) => match action_of(&input) {
                        Some(action) => self.key(step.frame, action)?,
                        None => continue,
                    },
                    _ => continue,
                };
            };
        }

        Ok(())
    }

    fn read_input(&self, tick: Duration) -> std::io::Result<Option<Input>> {
        let mut left = tick;

        loop {
            if self.stop.as_ref().is_some_and(|stop| stop.has_changed().unwrap_or(true)) {
                return Ok(Some(Input::Interrupt));
            }

            let wait = left.min(TIME_BETWEEN_TWO_LOOKS_AT_THE_STOP);

            if event::poll(wait)? {
                return Ok(match event::read()? {
                    Event::Key(key) if key.kind != KeyEventKind::Release => Some(input_of(key)),
                    _ => None,
                });
            }

            left -= wait;

            if left.is_zero() {
                return Ok(None);
            }
        }
    }

    fn key(&self, {{ if not .Key.ReadsFrame }}_{{ end }}frame: Frame, action: &'static str) -> Result<Step, TuiDriverError> {
        let input = format!("the key of {action}");
{{ template "step" .Key }}
    }

    fn line(&self, {{ if not .Line.ReadsFrame }}_{{ end }}frame: Frame, text: String) -> Result<Step, TuiDriverError> {
        let input = format!("the line {text:?}");
{{ template "step" .Line }}
    }

    fn tick(&self, {{ if not .Tick.ReadsFrame }}_{{ end }}frame: Frame) -> Result<Step, TuiDriverError> {
        let input = "a tick".to_string();
{{ template "step" .Tick }}
    }
}

impl Drop for TuiDriver {
    fn drop(&mut self) {
        if !self.is_open {
            return;
        }

        if let Err(error) = leave_the_terminal() {
            eprintln!("{}", crate::types::logs::error(format_args!("leaving the terminal of a dropped driver: {error}")));
        }
    }
}

fn running(input: String) -> impl FnOnce(ControllerError) -> TuiDriverError {
    move |source| TuiDriverError::Controller { input, source }
}

fn is_too_small((width, height): (u16, u16)) -> bool {
    let is_known = width > 0 && height > 0;
    let fits = usize::from(width) >= WIDTH && height >= NEEDED_HEIGHT;

    is_known && !fits
}

fn needed_size() -> String {
    format!("the program needs {WIDTH} columns and {NEEDED_HEIGHT} lines")
}

fn needed_size_inside((width, height): (u16, u16)) -> Vec<String> {
    let (width, height) = (usize::from(width), usize::from(height));
    let sentence = lines_of(&format!("{}, Control C ends it", needed_size()), width);

    if sentence.len() <= height && sentence.iter().all(|line| line.len() <= width) {
        return sentence;
    }

    vec![format!("{WIDTH}x{NEEDED_HEIGHT}")]
}

fn lines_of(text: &str, width: usize) -> Vec<String> {
    let mut lines: Vec<String> = Vec::new();

    for word in text.split(' ') {
        match lines.last_mut() {
            Some(line) if line.len() + 1 + word.len() <= width => {
                line.push(' ');
                line.push_str(word);
            }
            _ => lines.push(word.to_string()),
        }
    }

    lines
}

fn enter_the_terminal() -> std::io::Result<()> {
    terminal::enable_raw_mode()?;

    if let Err(source) = execute!(stdout(), EnterAlternateScreen, DisableLineWrap, cursor::Hide) {
        terminal::disable_raw_mode()?;

        return Err(source);
    }

    Ok(())
}

fn listen_for_a_new_window_size() -> std::io::Result<()> {
    event::poll(Duration::ZERO).map(|_| ())
}

fn leave_the_terminal() -> std::io::Result<()> {
    let shown = execute!(stdout(), cursor::Show, EnableLineWrap, LeaveAlternateScreen);

    terminal::disable_raw_mode().and(shown)
}

fn draw(frame: &Frame, prompt: Option<&str>) -> std::io::Result<()> {
    let mut out = stdout();

    queue!(out, Clear(ClearType::All))?;

    let size = terminal::size()?;

    if is_too_small(size) {
        for (y, line) in (0..).zip(needed_size_inside(size)) {
            queue!(out, cursor::MoveTo(0, y), Print(line))?;
        }

        queue!(out, cursor::Hide)?;

        return out.flush();
    }

    for (y, row) in (0..HEIGHT).zip(&frame.rows) {
        queue!(out, cursor::MoveTo(0, y), Print(row))?;
    }

    queue!(out, cursor::MoveTo(0, HEIGHT), Print(&frame.status))?;
    queue!(out, cursor::MoveTo(0, HEIGHT + 1), Print(&frame.message))?;

    match prompt {
        Some(text) => queue!(out, cursor::MoveTo(0, HEIGHT + 2), Print("> "), Print(text), cursor::Show)?,
        None => queue!(out, cursor::Hide)?,
    }

    out.flush()
}

fn input_of(key: KeyEvent) -> Input {
    if key.modifiers.contains(KeyModifiers::CONTROL) && key.code == KeyCode::Char('c') {
        return Input::Interrupt;
    }

    match key.code {
        KeyCode::Char(letter) => Input::Char(letter),
        KeyCode::Enter => Input::Enter,
        KeyCode::Backspace => Input::Backspace,
        KeyCode::Esc => Input::Escape,
        KeyCode::Up => Input::Up,
        KeyCode::Down => Input::Down,
        KeyCode::Left => Input::Left,
        KeyCode::Right => Input::Right,
        _ => Input::Other,
    }
}

fn action_of(input: &Input) -> Option<&'static str> {
    match input {
{{- range .Bindings }}
        {{ .Patterns }} => Some({{ quote .Action }}),
{{- end }}
        _ => None,
    }
}
{{ end -}}
`
