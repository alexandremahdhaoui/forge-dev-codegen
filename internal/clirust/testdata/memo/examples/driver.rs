use std::sync::Arc;

use memo::cli::controller::changes::{ChangesController, ChangesError, CheckedChanges, StateController};
use memo::cli::controller::command_error::CommandError;
use memo::cli::controller::show_port::ShowController;
use memo::cli::driver::changes::ChangesDriver;
use memo::cli::driver::screen::{DriverError, Screen};
use memo::cli::driver::show_driver::ShowDriver;
use memo::cli::types::input::{Mood, ShowInput, WriteInput};
use memo::cli::types::run::{RunReport, ShownChange};

const SECRET: &str = "typed-secret";

#[derive(Debug, thiserror::Error)]
#[error("the disk is full")]
struct FullDisk;

#[derive(Clone)]
struct Fixed {
    case: String,
    before: Option<Vec<u8>>,
    after: Option<Vec<u8>>,
    from_history: bool,
}

fn failed(kept: &str) -> ChangesError {
    ChangesError {
        result: "The run is not complete",
        kept: vec![kept.to_string()],
        source: Box::new(FullDisk),
    }
}

impl StateController for Fixed {
    fn warning(&self) -> Option<String> {
        match self.case.as_str() {
            "warning" => Some("a run stopped".to_string()),
            SECRET => Some(format!("a run with {SECRET} stopped")),
            _ => None,
        }
    }

    fn recover(&self) -> Result<RunReport, ChangesError> {
        match self.case.as_str() {
            "recovered" => Ok(RunReport {
                taken_back: 1,
                finished: 2,
                kept: vec!["recovered.txt".to_string()],
            }),
            "unrecovered" => Err(failed("unrecovered.txt")),
            _ => Ok(RunReport::default()),
        }
    }
}

impl ChangesController<WriteInput> for Fixed {
    fn check(&self, _input: &WriteInput) -> Result<Box<dyn CheckedChanges>, ChangesError> {
        Ok(Box::new(self.clone()))
    }
}

impl CheckedChanges for Fixed {
    fn show(&self) -> Vec<ShownChange> {
        vec![ShownChange {
            action: "change".to_string(),
            target: "a.txt".to_string(),
            before: self.before.clone(),
            after: self.after.clone(),
            from_history: self.from_history,
            mode_before: Some(0o600),
            mode_after: Some(0o600),
        }]
    }

    fn perform(self: Box<Self>) -> Result<RunReport, ChangesError> {
        match self.case.as_str() {
            "kept" => Ok(RunReport {
                kept: vec!["done.txt".to_string()],
                ..RunReport::default()
            }),
            SECRET => Ok(RunReport {
                kept: vec![format!("{SECRET}.txt")],
                ..RunReport::default()
            }),
            "failed" => Err(failed("failed.txt")),
            _ => Ok(RunReport::default()),
        }
    }
}

impl ShowController for Fixed {
    fn run(&self, _input: &ShowInput) -> Result<String, CommandError> {
        Ok("shown".to_string())
    }
}

fn run(command: &str, fixed: Fixed) -> Result<(), DriverError> {
    let state = Arc::new(fixed.clone());
    let screen = Screen::new(match fixed.case.as_str() {
        "no secret entry" => Some(Vec::new()),
        SECRET => Some(vec![SECRET.to_string()]),
        _ => None,
    });
    let input = WriteInput {
        api_token: String::new(),
        mood: Mood::Calm,
        tags: Vec::new(),
        text: String::new(),
        title: String::new(),
    };

    match command {
        "show" => ShowDriver::new(Arc::new(fixed), state, screen).print(&ShowInput { title: String::new() }),
        "preview" => ChangesDriver::new(Arc::new(fixed), state, screen).preview(&input),
        _ => ChangesDriver::new(Arc::new(fixed), state, screen).perform(&input, true),
    }
}

fn main() {
    let words: Vec<String> = std::env::args().skip(1).collect();
    let content = |at: usize| words.get(at).and_then(|path| std::fs::read(path).ok());
    let fixed = Fixed {
        case: words[1].clone(),
        before: content(2),
        after: content(3),
        from_history: words.get(4).is_some_and(|word| word == "history"),
    };

    if let Err(error) = run(&words[0], fixed) {
        eprintln!("{error}");
        std::process::exit(1);
    }
}
