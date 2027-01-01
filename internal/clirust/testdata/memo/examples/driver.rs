#![allow(clippy::disallowed_macros, clippy::disallowed_methods, clippy::disallowed_types)]

use std::sync::Arc;

use memo::controller::changes::{ChangesController, ChangesError, CheckedChanges, StateController};
use memo::controller::{ControllerError, ShowController};
use memo::driver::cli::changes::ChangesDriver;
use memo::driver::cli::screen::{DriverError, Screen};
use memo::driver::cli::ShowDriver;
use memo::types::draft::Draft;
use memo::types::memo::Memo;
use memo::types::mood::Mood;
use memo::types::run::{Applied, RunReport, ShownChange};
use memo::types::title::Title;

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
        result: "The command stopped before its end",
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

impl ChangesController<Draft> for Fixed {
    fn check(&self, _input: &Draft) -> Result<Box<dyn CheckedChanges>, ChangesError> {
        Ok(Box::new(self.clone()))
    }
}

impl CheckedChanges for Fixed {
    fn show(&self) -> Vec<ShownChange> {
        let announcement = ShownChange::announcement("line 14 gets lost: a\tb\u{1b}[31m");

        match self.case.as_str() {
            "only an announcement" => vec![announcement],
            "announcement" => vec![announcement, self.change()],
            "only the record" | "only a failure" => Vec::new(),
            _ => vec![self.change()],
        }
    }

    fn failures(&self) -> Vec<String> {
        match self.case.as_str() {
            "failure" | "only a failure" | "failed" => {
                vec!["cannot fetch\n\u{1b}[31mthe disk".to_string(), "cannot push".to_string()]
            }
            _ => Vec::new(),
        }
    }

    fn perform(self: Box<Self>) -> Result<RunReport, ChangesError> {
        match self.case.as_str() {
            "kept" => Ok(RunReport {
                kept: vec!["done.txt".to_string()],
                ..RunReport::default()
            }),
            "only the record" => Ok(RunReport {
                kept: vec!["record".to_string()],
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

impl Fixed {
    fn change(&self) -> ShownChange {
        ShownChange {
            action: "change".to_string(),
            target: "a.txt".to_string(),
            before: self.before.clone(),
            after: self.after.clone(),
            from_history: self.from_history,
            mode_before: self.before.as_ref().map(|_| 0o600),
            mode_after: self.after.as_ref().map(|_| 0o600),
        }
    }
}

impl ShowController for Fixed {
    fn find(&self, input: Title) -> Result<Memo, ControllerError> {
        Ok(Memo {
            id: input.title,
            text: "shown".to_string(),
        })
    }
}

fn run(command: &str, fixed: Fixed) -> Result<(), DriverError> {
    let state = Arc::new(fixed.clone());
    let screen = Screen::new(match fixed.case.as_str() {
        "no secret entry" => Some(Vec::new()),
        SECRET => Some(vec![SECRET.to_string()]),
        _ => None,
    });
    let input = Draft {
        api_token: String::new(),
        mood: Mood::Calm,
        tags: Vec::new(),
        text: String::new(),
        title: String::new(),
    };

    match command {
        "show" => ShowDriver::new(Arc::new(fixed), state, screen)
            .run(Title { title: String::new() })
            .map(|_| ()),
        "preview" => ChangesDriver::new(Arc::new(fixed), state, screen).preview(&input),
        "review" | "apply" | "apply another list" => {
            let approved = match command {
                "apply another list" => Fixed { after: None, ..fixed.clone() },
                _ => fixed.clone(),
            };
            let approved = ChangesDriver::new(Arc::new(approved), state.clone(), Screen::new(None)).review(&input)?;
            let driver = ChangesDriver::new(Arc::new(fixed), state, screen);

            if command == "review" {
                println!("{}", driver.review(&input)?.text);
                return Ok(());
            }

            match driver.apply(&input, &approved)? {
                Applied::Done { text, has_problems } => println!("{text}\nproblems: {has_problems}"),
                Applied::ListIsNew(review) => println!("the list is new\n{}", review.text),
            }

            Ok(())
        }
        _ => ChangesDriver::new(Arc::new(fixed), state, screen).perform(&input, command != "ask"),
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
