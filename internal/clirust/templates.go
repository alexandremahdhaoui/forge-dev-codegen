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

package clirust

import (
	"text/template"

	"github.com/alexandremahdhaoui/forge-dev-codegen/internal/rustlayers"
)

var templates = template.Must(template.New("clirust").Funcs(functions).Funcs(rustlayers.TemplateFunctions).Parse(`
{{- define "cell_mod" -}}
{{ .Header }}

{{ mounts .Layers }}
{{- end -}}

{{- define "layer_mod" -}}
{{ .Header }}
{{ lints .Layer }}
{{ range .Mounts }}
{{ if .Implementation }}{{ implementation $.Layer }}{{ end }}pub mod {{ .Module }};
{{- end }}
{{- range .Handwritten }}

{{ implementation $.Layer }}mod {{ . }};
{{- end }}
{{- range .Mounts }}

{{ if .Implementation }}{{ implementation $.Layer }}{{ end }}pub use {{ .Module }} as {{ .Alias }};
{{- end }}
{{ end -}}

{{- define "program" -}}
{{ .Header }}

pub struct Program {
    pub name: &'static str,
    pub version: &'static str,
    pub about: &'static str,
    pub flags: &'static [Flag],
    pub commands: &'static [Command],
}

pub struct Command {
    pub name: &'static str,
    pub about: &'static str,
    pub arguments: &'static [Argument],
    pub flags: &'static [Flag],
    pub asks: bool,
}

pub struct Argument {
    pub name: &'static str,
    pub value: &'static str,
    pub required: bool,
    pub repeats: bool,
    pub secret: bool,
    pub help: &'static str,
}

pub struct Flag {
    pub name: &'static str,
    pub value: &'static str,
    pub switch: bool,
    pub secret: bool,
    pub help: &'static str,
}

#[derive(Default)]
pub struct Invocation {
    pub command: String,
    pub arguments: Vec<String>,
    pub force: bool,
}
{{ end -}}

{{- define "input" -}}
{{ .Header }}
{{ if .Maps }}
use std::collections::BTreeMap;
{{- end }}
{{- if .Paths }}
use std::path::PathBuf;
{{- end }}
{{- if or .Maps .Paths }}
{{ end }}
{{- range .Enums }}
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum {{ .Name }} {
{{- range .Values }}
    {{ .Variant }},
{{- end }}
}

impl {{ .Name }} {
    pub fn as_str(&self) -> &'static str {
        match self {
{{- range .Values }}
            Self::{{ .Variant }} => {{ quote .Text }},
{{- end }}
        }
    }
}
{{ end }}
{{- range .Commands }}
#[derive({{ if not .Secret }}Debug, {{ end }}Clone, PartialEq, Eq)]
pub struct {{ .Pascal }}Input {
{{- range .Fields }}
    pub {{ .Name }}: {{ .Type }},
{{- end }}
}
{{ if .Secret }}
impl std::fmt::Debug for {{ .Pascal }}Input {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("{{ .Pascal }}Input")
{{- range .Fields }}
            .field("{{ .Shown }}", &{{ if .Secret }}format_args!("hidden"){{ else }}self.{{ .Name }}{{ end }})
{{- end }}
            .finish()
    }
}
{{ end }}
{{- end }}
{{- end -}}

{{- define "command_error" -}}
{{ .Header }}

#[derive(Debug, thiserror::Error)]
#[error(transparent)]
pub struct CommandError(Reason);

#[derive(Debug, thiserror::Error)]
enum Reason {
{{- if .Errors }}
    #[error("{0}")]
    Refused(String),
{{- end }}
{{- if .PortErrors }}
    #[error(transparent)]
    Port(Box<dyn std::error::Error + Send + Sync>),
{{- end }}
}
{{- if .Errors }}

impl CommandError {
{{- range $i, $error := .Errors }}{{ if $i }}
{{ end }}
    pub fn {{ .Function }}({{ range $i, $name := .Arguments }}{{ if $i }}, {{ end }}{{ $name }}: impl std::fmt::Display{{ end }}) -> Self {
{{- if .Shown }}
        Self(Reason::Refused(format!({{ quote .Format }}{{ range .Shown }}, escaped(&{{ . }}){{ end }})))
{{- else }}
        Self(Reason::Refused({{ quote .Format }}.to_string()))
{{- end }}
    }
{{- end }}
}
{{- end }}
{{- if .PortErrors }}

pub trait PortError: std::error::Error + Send + Sync + 'static {}

impl<E: PortError> From<E> for CommandError {
    fn from(error: E) -> Self {
        Self(Reason::Port(Box::new(error)))
    }
}
{{- end }}
{{- if .Escapes }}

fn escaped(value: &impl std::fmt::Display) -> String {
    let quoted = format!("{:?}", value.to_string());

    quoted[1..quoted.len() - 1].to_string()
}
{{- end }}
{{ end -}}

{{- define "port_errors" -}}
{{ .Header }}

use {{ .CratePath }}controller::command_error::PortError;
{{ range .PortErrors }}
impl PortError for {{ . }} {}
{{ end }}
{{- end -}}

{{- define "controller_port" -}}
{{ .Cell.Header }}

{{ $path := .Cell.CratePath }}{{ with .Command -}}
use {{ $path }}controller::command_error::CommandError;
{{- if .Changes }}
use {{ $path }}types::{{ .Snake }}_ports::{{ .Pascal }}Changes;
{{- end }}
use {{ $path }}types::input::{{ .Pascal }}Input;

#[cfg_attr(test, mockall::automock)]
pub trait {{ .Pascal }}Controller: Send + Sync {
{{- if .Changes }}
    fn run(&self, input: &{{ .Pascal }}Input, changes: &mut {{ .Pascal }}Changes) -> Result<(), CommandError>;
{{- else }}
    fn run(&self, input: &{{ .Pascal }}Input) -> Result<String, CommandError>;
{{- end }}
}
{{ end }}{{ end -}}

{{- define "controller" -}}
{{ .Cell.Header }}
{{ $path := .Cell.CratePath }}{{ with .Command }}
{{- if or .HasPorts .Changes }}
use std::sync::Arc;
{{ end }}
{{- range .Foreign }}
use crate::port::{{ .Snake }}::{{ .Trait }};
{{- end }}
{{- if .Changes }}
use {{ $path }}controller::changes::{self, ChangesError};
use {{ $path }}controller::changes_run;
use {{ $path }}controller::{{ .Snake }}_port::{{ .Pascal }}Controller;
{{- end }}
{{- if .Reads }}
use {{ $path }}port::{{ .Snake }}_reads::{{ .Pascal }}Reads;
{{- end }}
{{- if .Changes }}
use {{ $path }}port::run::Run;
use {{ $path }}types::{{ .Snake }}_ports::{ {{- .Pascal }}Changes, {{ .Pascal }}Settings};
use {{ $path }}types::input::{{ .Pascal }}Input;
{{- end }}
{{ if or .HasPorts .Changes }}
{{ end -}}
pub struct {{ .Pascal }}ControllerPorts {
{{- template "port_fields" . }}
}

{{ if .HasPorts }}#[allow(dead_code)]
{{ end }}pub struct {{ .Pascal }}ControllerImpl {
{{- if .Reads }}
    pub(crate) reads: Arc<dyn {{ .Pascal }}Reads>,
{{- end }}
{{- range .Foreign }}
    pub(crate) {{ .Snake }}: Arc<dyn {{ .Trait }} + Send + Sync>,
{{- end }}
}

impl {{ .Pascal }}ControllerImpl {
    pub fn new({{ if .HasPorts }}ports{{ else }}_{{ end }}: {{ .Pascal }}ControllerPorts) -> Self {
        Self {
{{- if .Reads }}
            reads: ports.reads,
{{- end }}
{{- range .Foreign }}
            {{ .Snake }}: ports.{{ .Snake }},
{{- end }}
        }
    }
}
{{- if .Changes }}

pub struct {{ .Pascal }}ChangesControllerImpl {
    controller: Arc<dyn {{ .Pascal }}Controller>,
    run: Arc<dyn Run>,
    settings: {{ .Pascal }}Settings,
}

impl {{ .Pascal }}ChangesControllerImpl {
    pub fn new(controller: Arc<dyn {{ .Pascal }}Controller>, run: Arc<dyn Run>, settings: {{ .Pascal }}Settings) -> Self {
        Self {
            controller,
            run,
            settings,
        }
    }
}

impl changes::ChangesController<{{ .Pascal }}Input> for {{ .Pascal }}ChangesControllerImpl {
    fn check(&self, input: &{{ .Pascal }}Input) -> Result<Box<dyn changes::CheckedChanges>, ChangesError> {
        let mut list = {{ .Pascal }}Changes::new(&self.settings);

        self.controller.run(input, &mut list).map_err(ChangesError::refused)?;

        changes_run::check(&*self.run, list.into_list())
    }
}
{{- end }}
{{ end }}{{ end -}}

{{- define "port_fields" }}
{{- if .Reads }}
    pub reads: Arc<dyn {{ .Pascal }}Reads>,
{{- end }}
{{- range .Foreign }}
    pub {{ .Snake }}: Arc<dyn {{ .Trait }} + Send + Sync>,
{{- end }}
{{- end -}}

{{- define "changes_controller" -}}
{{ .Header }}

use std::error::Error;

use {{ .CratePath }}types::run::{RunReport, ShownChange};

#[derive(Debug, thiserror::Error)]
#[error("{result}")]
pub struct ChangesError {
    pub result: &'static str,
    pub kept: Vec<String>,
    #[source]
    pub source: Box<dyn Error + Send + Sync>,
}

#[cfg_attr(test, mockall::automock)]
pub trait StateController: Send + Sync {
    fn warning(&self) -> Option<String>;
    fn recover(&self) -> Result<RunReport, ChangesError>;
}

#[cfg_attr(test, mockall::automock)]
pub trait ChangesController<Input: Send + Sync + 'static>: Send + Sync {
    fn check(&self, input: &Input) -> Result<Box<dyn CheckedChanges>, ChangesError>;
}

#[cfg_attr(test, mockall::automock)]
pub trait CheckedChanges: Send {
    fn show(&self) -> Vec<ShownChange>;
    fn perform(self: Box<Self>) -> Result<RunReport, ChangesError>;
}

impl ChangesError {
    pub fn refused(source: impl Error + Send + Sync + 'static) -> Self {
        Self {
            result: "Nothing changed",
            kept: Vec::new(),
            source: Box::new(source),
        }
    }
}
{{ end -}}

{{- define "changes_run" -}}
{{ .Header }}

use std::sync::Arc;

use {{ .CratePath }}controller::changes::{ChangesError, CheckedChanges, StateController};
use {{ .CratePath }}port::run::{CheckedRun, Run, RunError};
use {{ .CratePath }}types::run::{Change, RunReport, ShownChange};

pub struct StateControllerImpl {
    run: Arc<dyn Run>,
}

struct CheckedList(Box<dyn CheckedRun>);

impl From<RunError> for ChangesError {
    fn from(error: RunError) -> Self {
        let (result, kept) = match &error {
            RunError::Busy | RunError::Refused { .. } => ("Nothing changed", Vec::new()),
            RunError::WentBack { report, .. } => ("Nothing changed", report.kept.clone()),
            RunError::Stopped { .. } | RunError::NotSent { .. } => ("The run is not complete", Vec::new()),
        };

        Self {
            result,
            kept,
            source: Box::new(error),
        }
    }
}

impl StateControllerImpl {
    pub fn new(run: Arc<dyn Run>) -> Self {
        Self { run }
    }
}

impl StateController for StateControllerImpl {
    fn warning(&self) -> Option<String> {
        self.run.warning()
    }

    fn recover(&self) -> Result<RunReport, ChangesError> {
        Ok(self.run.recover()?)
    }
}

impl CheckedChanges for CheckedList {
    fn show(&self) -> Vec<ShownChange> {
        self.0.show()
    }

    fn perform(self: Box<Self>) -> Result<RunReport, ChangesError> {
        Ok(self.0.perform()?)
    }
}

pub(crate) fn check(run: &dyn Run, changes: Vec<Change>) -> Result<Box<dyn CheckedChanges>, ChangesError> {
    Ok(Box::new(CheckedList(run.check(changes)?)))
}
{{ end -}}

{{- define "driver" -}}
{{ .Cell.Header }}

use std::sync::Arc;

{{ $path := .Cell.CratePath }}{{ $changes := .Cell.Changes }}{{ with .Command -}}
{{ if $changes -}}
use {{ $path }}controller::changes;
{{ end -}}
use {{ $path }}controller::{{ .Snake }}_port::{{ .Pascal }}Controller;
use {{ $path }}driver::screen::{DriverError, Screen};
use {{ $path }}types::input::{{ .Pascal }}Input;

pub struct {{ .Pascal }}Driver {
    controller: Arc<dyn {{ .Pascal }}Controller>,
{{- if $changes }}
    state: Arc<dyn changes::StateController>,
{{- end }}
    screen: Screen,
}

impl {{ .Pascal }}Driver {
    pub fn new(
        controller: Arc<dyn {{ .Pascal }}Controller>,
{{- if $changes }}
        state: Arc<dyn changes::StateController>,
{{- end }}
        screen: Screen,
    ) -> Self {
        Self {
            controller,
{{- if $changes }}
            state,
{{- end }}
            screen,
        }
    }

    pub fn print(&self, input: &{{ .Pascal }}Input) -> Result<(), DriverError> {
{{- if $changes }}
        self.screen.warn(self.state.warning());
{{ end }}
        let text = self
            .controller
            .run(input)
            .map_err(|error| self.screen.error(Some("running {{ .Name }}"), &error))?;

        self.screen.print(&text)
    }
}
{{ end }}{{ end -}}

{{- define "changes_driver" -}}
{{ .Header }}

use std::sync::Arc;

use {{ .CratePath }}controller::changes::{ChangesController, ChangesError, CheckedChanges, StateController};
use {{ .CratePath }}driver::screen::{DriverError, Screen};
use {{ .CratePath }}types::run::RunReport;

pub struct ChangesDriver<Input: Send + Sync + 'static> {
    controller: Arc<dyn ChangesController<Input>>,
    state: Arc<dyn StateController>,
    screen: Screen,
}

impl<Input: Send + Sync + 'static> ChangesDriver<Input> {
    pub fn new(
        controller: Arc<dyn ChangesController<Input>>,
        state: Arc<dyn StateController>,
        screen: Screen,
    ) -> Self {
        Self {
            controller,
            state,
            screen,
        }
    }

    pub fn perform(&self, input: &Input, force: bool) -> Result<(), DriverError> {
        let recovered = self.state.recover().map_err(|error| self.explain(error))?;
        self.report("The last run stopped in the middle.", &recovered);

        let checked = self.show(input)?;
        let count = checked.show().len();

        if count == 0 {
            return self.screen.print("Nothing to do");
        }

        if !force {
            self.screen.ask(count)?;
        }

        let done = checked.perform().map_err(|error| self.explain(error))?;
        self.keep(&done.kept);
        self.screen.print("Done")
    }

    pub fn preview(&self, input: &Input) -> Result<(), DriverError> {
        self.screen.warn(self.state.warning());

        if self.show(input)?.show().is_empty() {
            return self.screen.print("Nothing to do");
        }

        Ok(())
    }

    fn show(&self, input: &Input) -> Result<Box<dyn CheckedChanges>, DriverError> {
        let checked = self.controller.check(input).map_err(|error| self.explain(error))?;

        for change in checked.show() {
            self.screen.show(&change)?;
        }

        Ok(checked)
    }

    fn report(&self, start: &str, report: &RunReport) {
        if report.taken_back + report.finished > 0 {
            self.screen.warn(Some(format!(
                "{start} Taken back: {}. Finished: {}.",
                report.taken_back, report.finished
            )));
        }

        self.keep(&report.kept);
    }

    fn keep(&self, files: &[String]) {
        for file in files {
            self.screen.warn(Some(format!("Kept: {file}")));
        }
    }

    fn explain(&self, error: ChangesError) -> DriverError {
        self.keep(&error.kept);
        self.screen.error(None, &error)
    }
}
{{ end -}}

{{- define "screen" -}}
{{ .Header }}

{{ if .Changes -}}
use std::collections::HashMap;
{{ end -}}
use std::io::Write;
{{ if .Changes }}
use {{ .CratePath }}types::run::ShownChange;
{{ end }}
#[derive(Debug, thiserror::Error)]
#[error("{0}")]
pub struct DriverError(String);

pub struct Screen {
    secrets: Vec<String>,
{{- if .Changes }}
    reads_a_secret: bool,
{{- end }}
}

impl Screen {
    pub fn new(read: Option<Vec<String>>) -> Self {
{{- if .Changes }}
        let reads_a_secret = read.is_some();
{{- end }}
        let mut secrets = read.unwrap_or_default();
        secrets.retain(|secret| !secret.is_empty());

        for at in 0..secrets.len() {
            let quoted = format!("{:?}", secrets[at]);
            secrets.push(quoted[1..quoted.len() - 1].to_string());
        }

        secrets.sort_by_key(|secret| std::cmp::Reverse(secret.len()));

        Self {
            secrets,
{{- if .Changes }}
            reads_a_secret,
{{- end }}
        }
    }

    pub fn print(&self, text: &str) -> Result<(), DriverError> {
        let text = self.hide(text);
        let end = if text.is_empty() || text.ends_with('\n') { "" } else { "\n" };

        self.write(&[&text, end].concat())
    }

    pub fn warn(&self, text: Option<String>) {
        if let Some(text) = text {
            eprintln!("{}", self.hide(&text));
        }
    }

    pub fn error(&self, action: Option<&str>, error: &dyn std::error::Error) -> DriverError {
        let mut parts: Vec<String> = action.into_iter().map(str::to_string).collect();
        let mut source = Some(error);

        while let Some(current) = source {
            parts.push(current.to_string());
            source = current.source();
        }

        DriverError(self.hide(&parts.join(": ")))
    }
{{- if .Changes }}

    pub fn show(&self, change: &ShownChange) -> Result<(), DriverError> {
        let mut lines = vec![printable(&self.hide(&format!("{} {}", change.action, change.target)))];
        let before = self.lines(change.before.as_deref());
        let after = self.lines(change.after.as_deref());

        let (same, exact) = same_lines(&before, &after);

        if !exact {
            lines.push("  the file has too many repeated lines for an exact comparison".to_string());
        }

        if self.reads_a_secret && (change.before.is_some() || change.from_history) {
            lines.extend(hidden_lines('-', before.len() - same.len()));
            lines.extend(hidden_lines('+', after.len() - same.len()));
        } else {
            let (mut old, mut new) = (0, 0);

            for &(same_old, same_new) in same.iter().chain([&(before.len(), after.len())]) {
                lines.extend(before[old..same_old].iter().map(|line| format!("  - {line}")));
                lines.extend(after[new..same_new].iter().map(|line| format!("  + {line}")));

                (old, new) = (same_old + 1, same_new + 1);
            }
        }

        if let (Some(before), Some(after)) = (change.mode_before, change.mode_after) {
            if before != after {
                lines.push(format!("  the mode changes from {before:03o} to {after:03o}"));
            }
        }

        if let (Some(before), Some(after)) = (&change.before, &change.after) {
            let (old_breaks, new_breaks) = (self.line_breaks(before), self.line_breaks(after));
            let other_breaks = same
                .iter()
                .filter(|&&(old, new)| matches!((old_breaks[old], new_breaks[new]), (Some(a), Some(b)) if a != b))
                .count();

            lines.extend(line_break_notes(before, after, other_breaks));

            if lines.len() == 1 && before != after {
                lines.push("  the difference has no visible line".to_string());
            }
        }

        self.write(&[&lines.join("\n"), "\n"].concat())
    }

    pub fn ask(&self, count: usize) -> Result<(), DriverError> {
        let changes = if count == 1 { "this change" } else { "these changes" };
        self.write(&format!("Perform {changes}? [y/N] "))?;

        let mut answer = String::new();
        let read = std::io::stdin()
            .read_line(&mut answer)
            .map_err(|error| self.error(Some("Nothing changed: reading the answer"), &error))?;

        if read == 0 {
            return Err(DriverError(
                "Nothing changed: the question got no answer, --force skips the question".to_string(),
            ));
        }

        match answer.trim().to_ascii_lowercase().as_str() {
            "y" | "yes" => Ok(()),
            _ => Err(DriverError("Nothing changed: the answer was no".to_string())),
        }
    }

    fn lines(&self, content: Option<&[u8]>) -> Vec<String> {
        match content.map(std::str::from_utf8) {
            None => Vec::new(),
            Some(Ok(text)) => self.hide(text).lines().map(printable).collect(),
            Some(Err(_)) => vec![format!("{} bytes that are no text", content.map_or(0, <[u8]>::len))],
        }
    }

    fn line_breaks(&self, content: &[u8]) -> Vec<Option<&'static str>> {
        match std::str::from_utf8(content) {
            Ok(text) => self.hide(text).split_inclusive('\n').map(line_endings).collect(),
            Err(_) => vec![None],
        }
    }
{{- end }}

    fn hide(&self, text: &str) -> String {
        self.secrets
            .iter()
            .fold(text.to_string(), |text, secret| text.replace(secret.as_str(), "hidden"))
    }

    fn write(&self, text: &str) -> Result<(), DriverError> {
        let mut out = std::io::stdout().lock();

        out.write_all(text.as_bytes())
            .and_then(|()| out.flush())
            .map_err(|error| self.error(Some("writing the output"), &error))
    }
}
{{- if .Changes }}

const MOST_COMPARED_PAIRS: usize = 1_000_000;

fn hidden_lines(sign: char, count: usize) -> Option<String> {
    let lines = match count {
        0 => return None,
        1 => "1 line is".to_string(),
        _ => format!("{count} lines are"),
    };

    Some(format!("  {sign} {lines} hidden, because the command reads a secret"))
}

fn same_lines(before: &[String], after: &[String]) -> (Vec<(usize, usize)>, bool) {
    let start = before.iter().zip(after).take_while(|(a, b)| a == b).count();
    let end = before[start..]
        .iter()
        .rev()
        .zip(after[start..].iter().rev())
        .take_while(|(a, b)| a == b)
        .count();

    let mut places: HashMap<&str, Vec<usize>> = HashMap::new();
    for new in (start..after.len() - end).rev() {
        places.entry(&after[new]).or_default().push(new);
    }

    let equal_pairs: usize = before[start..before.len() - end]
        .iter()
        .filter_map(|line| places.get(line.as_str()).map(Vec::len))
        .sum();

    let exact = equal_pairs <= MOST_COMPARED_PAIRS;

    if !exact {
        places.clear();
    }

    let mut pairs: Vec<(usize, usize, Option<usize>)> = Vec::new();
    let mut last_of_length: Vec<usize> = Vec::new();

    for (old, line) in before.iter().enumerate().take(before.len() - end).skip(start) {
        for &new in places.get(line.as_str()).into_iter().flatten() {
            let length = last_of_length.partition_point(|&pair| pairs[pair].1 < new);

            if last_of_length.get(length).is_some_and(|&pair| pairs[pair].1 == new) {
                continue;
            }

            pairs.push((old, new, length.checked_sub(1).map(|shorter| last_of_length[shorter])));

            match last_of_length.get_mut(length) {
                Some(last) => *last = pairs.len() - 1,
                None => last_of_length.push(pairs.len() - 1),
            }
        }
    }

    let mut middle = Vec::new();
    let mut next = last_of_length.last().copied();

    while let Some(pair) = next {
        let (old, new, earlier) = pairs[pair];
        middle.push((old, new));
        next = earlier;
    }

    let same_start = (0..start).map(|at| (at, at));
    let same_end = (1..=end).rev().map(|back| (before.len() - back, after.len() - back));

    (same_start.chain(middle.into_iter().rev()).chain(same_end).collect(), exact)
}

fn line_break_notes(before: &[u8], after: &[u8], other_breaks: usize) -> Vec<String> {
    let (Ok(before), Ok(after)) = (std::str::from_utf8(before), std::str::from_utf8(after)) else {
        return Vec::new();
    };

    let mut notes = Vec::new();

    if let (Some(old), Some(new)) = (line_endings(before), line_endings(after)) {
        match other_breaks {
            _ if old != new => notes.push(format!("  the line endings change from {old} to {new}")),
            0 => {}
            1 => notes.push("  1 equal line gets another line ending".to_string()),
            count => notes.push(format!("  {count} equal lines get another line ending")),
        }
    }

    if !before.is_empty() && !after.is_empty() {
        match (before.ends_with('\n'), after.ends_with('\n')) {
            (false, true) => notes.push("  the last line gets a line break".to_string()),
            (true, false) => notes.push("  the last line loses its line break".to_string()),
            _ => {}
        }
    }

    notes
}

fn line_endings(text: &str) -> Option<&'static str> {
    let windows = text.matches("\r\n").count();

    match text.matches('\n').count() {
        0 => None,
        all if all == windows => Some("CRLF"),
        _ if windows == 0 => Some("LF"),
        _ => Some("a mix of CRLF and LF"),
    }
}

fn printable(text: &str) -> String {
    text.chars()
        .map(|c| match c {
            '\t' => c.to_string(),
            c if c.is_control() => c.escape_default().to_string(),
            c => c.to_string(),
        })
        .collect()
}
{{- end }}
{{ end -}}

{{- define "command_line" -}}
{{ .Header }}

use std::ffi::OsString;

use clap::error::{ContextKind, ErrorKind};

use {{ .CratePath }}types::program::{Argument, Command, Flag, Invocation, Program};

const FORCE: &str = "force";

#[derive(Clone, Copy, PartialEq)]
enum Usage {
    Parsed,
    Shown,
}

pub fn read(program: &'static Program, words: Vec<OsString>) -> Result<Invocation, i32> {
    if let Some(at) = words.iter().position(|word| word.to_str().is_none()) {
        eprintln!("{}: {} is not UTF-8 text", program.name, place(program, &words, at));
        return Err(2);
    }

    let arguments: Vec<String> = words.into_iter().filter_map(|word| word.into_string().ok()).collect();
    let parse = |usage| {
        let line = std::iter::once(program.name).chain(arguments.iter().map(String::as_str));

        tool(program, usage).try_get_matches_from(line)
    };

    let matches = match parse(Usage::Parsed) {
        Ok(matches) => matches,
        Err(error) => return Err(explain(program, &arguments, &parse(Usage::Shown).err().unwrap_or(error))),
    };

    let called = program.commands.iter().find_map(|command| Some((command, matches.subcommand_matches(command.name)?)));

    let Some((command, words)) = called else {
        return Ok(Invocation::default());
    };

    if let Some(flag) = program.flags.iter().find(|flag| matches.contains_id(flag.name) && words.contains_id(flag.name)) {
        eprintln!(
            "{}: --{} is given twice, before and after the command {}, keep one of them",
            program.name, flag.name, command.name
        );
        return Err(2);
    }

    let typed = arguments.windows(2).any(|pair| pair[0].strip_prefix("--") == Some(FORCE) && pair[1] == "false");

    if typed && command.asks && false_follows_force(command, words) {
        eprintln!(
            "{}: --{FORCE} takes no value, so the word false behind it is unclear, leave --{FORCE} out to get the question, or put -- before false",
            program.name
        );
        return Err(2);
    }

    let general = program.flags.iter().flat_map(|flag| [given(flag.name, &matches), given(flag.name, words)].concat());

    Ok(Invocation {
        command: command.name.to_string(),
        arguments: general.chain(names(command).flat_map(|name| given(name, words))).collect(),
        force: command.asks && words.get_flag(FORCE),
    })
}

fn called(program: &'static Program, words: &[&str]) -> Option<(usize, &'static Command)> {
    let flags = || program.flags.iter().chain(program.commands.iter().flat_map(|command| command.flags));
    let mut at = 0;

    while let Some(name) = words.get(at)?.strip_prefix("--") {
        let takes_a_word = flags().any(|flag| flag.name == name && !flag.switch);
        at += if takes_a_word { 2 } else { 1 };
    }

    Some((at, program.commands.iter().find(|command| command.name == words[at])?))
}

fn misplaced(program: &'static Program, words: &[&str]) -> Option<(&'static str, &'static str)> {
    let (at, command) = called(program, words)?;
    let mut own = command.flags.iter().map(|flag| flag.name).chain(command.asks.then_some(FORCE));
    let names = || words[..at].iter().filter_map(|word| word.strip_prefix("--")?.split('=').next());

    own.find(|flag| names().any(|name| name == *flag)).map(|flag| (flag, command.name))
}

fn false_follows_force(command: &Command, words: &clap::ArgMatches) -> bool {
    let behind = words.get_flag(FORCE).then(|| words.index_of(FORCE)).flatten().map(|at| at + 1);

    command.arguments.iter().any(|argument| {
        let places = words.indices_of(argument.name).into_iter().flatten();
        let values = words.get_many::<String>(argument.name).into_iter().flatten();

        places.zip(values).any(|(at, value)| Some(at) == behind && value == "false")
    })
}

fn names(command: &'static Command) -> impl Iterator<Item = &'static str> {
    let flags = command.flags.iter().map(|flag| flag.name);

    flags.chain(command.arguments.iter().map(|argument| argument.name))
}

fn given(name: &'static str, words: &clap::ArgMatches) -> Vec<String> {
    let values = words.get_many::<String>(name).into_iter().flatten();

    values.map(|value| format!("--{name}={value}")).collect()
}

fn place(program: &'static Program, words: &[OsString], at: usize) -> String {
    let texts: Vec<&str> = words.iter().map(|word| word.to_str().unwrap_or_default()).collect();
    let own = called(program, &texts).map_or(&[][..], |(_, command)| command.flags);
    let known = |name: &str| program.flags.iter().chain(own).find(|flag| name.strip_prefix("--") == Some(flag.name));

    let text = words[at].to_string_lossy();
    let own = text.split_once('=').and_then(|(name, _)| known(name));
    let before = at.checked_sub(1).and_then(|before| words[before].to_str()).and_then(known);

    match own.or(before.filter(|flag| !flag.switch)) {
        Some(flag) => format!("the value of --{}", flag.name),
        None => format!("the argument {}", at + 1),
    }
}

fn tool(program: &'static Program, usage: Usage) -> clap::Command {
    clap::Command::new(program.name)
        .version(program.version)
        .about(program.about)
        .subcommand_required(true)
        .arg_required_else_help(true)
        .disable_help_subcommand(true)
        .args(program.flags.iter().map(general))
        .subcommands(program.commands.iter().map(|declared| command(declared, usage).args(program.flags.iter().map(general))))
}

fn general(declared: &'static Flag) -> clap::Arg {
    flag(declared).help_heading("General options")
}

fn command(command: &'static Command, usage: Usage) -> clap::Command {
    clap::Command::new(command.name)
        .about(command.about)
        .args(command.arguments.iter().map(|declared| argument(declared, usage)))
        .args(command.flags.iter().map(flag))
        .args(command.asks.then(force))
}

fn argument(argument: &'static Argument, usage: Usage) -> clap::Arg {
    let word = clap::Arg::new(argument.name)
        .value_name(argument.value)
        .help(argument.help)
        .required(argument.required && usage == Usage::Shown);

    if argument.repeats {
        word.num_args(0..).action(clap::ArgAction::Append)
    } else {
        word
    }
}

fn force() -> clap::Arg {
    clap::Arg::new(FORCE)
        .long(FORCE)
        .help("Perform the changes without the question")
        .action(clap::ArgAction::SetTrue)
}

fn flag(flag: &'static Flag) -> clap::Arg {
    let argument = clap::Arg::new(flag.name)
        .long(flag.name)
        .value_name(flag.value)
        .help(flag.help)
        .action(clap::ArgAction::Append)
        .allow_hyphen_values(true);

    if flag.switch {
        argument.num_args(0..=1).require_equals(true).default_missing_value("true")
    } else {
        argument.num_args(1)
    }
}

fn explain(program: &'static Program, arguments: &[String], error: &clap::Error) -> i32 {
    let words: Vec<&str> = arguments.iter().map(String::as_str).collect();

    let mut flags = program.flags.iter().chain(program.commands.iter().flat_map(|command| command.flags));
    let mut own_words = program.commands.iter().flat_map(|command| command.arguments);
    let reads_a_secret = flags.any(|flag| flag.secret) || own_words.any(|argument| argument.secret);

    if let (ErrorKind::UnknownArgument, Some((flag, command))) = (error.kind(), misplaced(program, &words)) {
        eprintln!(
            "{}: --{flag} is a flag of the command {command}, so put it after {command}",
            program.name
        );
        return error.exit_code();
    }

    match (error.kind(), error.get(ContextKind::InvalidSubcommand)) {
        (ErrorKind::InvalidSubcommand, _) if reads_a_secret => {
            eprintln!(
                "{}: an unknown command is hidden, because the program reads a secret, --help lists the commands",
                program.name
            );
        }
        (ErrorKind::InvalidSubcommand, Some(name)) => {
            eprintln!(
                "{}: unknown command {:?}, --help lists the commands",
                program.name,
                name.to_string()
            );
        }
        (ErrorKind::UnknownArgument, _) if reads_a_secret => {
            eprintln!(
                "{}: an unknown argument is hidden, because the program reads a secret, --help lists the arguments",
                program.name
            );
        }
        (ErrorKind::TooManyValues, _) if reads_a_secret => {
            eprintln!(
                "{}: a flag without a value got a value, which is hidden, because the program reads a secret",
                program.name
            );
        }
        _ => {
            let _ = error.print();
        }
    }

    error.exit_code()
}
{{ end -}}
`))
