use crate::cli::controller::command_error::CommandError;
use crate::cli::controller::write_impl::WriteControllerImpl;
use crate::cli::controller::write_port::WriteController;
use crate::cli::types::input::{Mood, WriteInput};
use crate::cli::types::run::{FileContent, ReadFile, WriteFile};
use crate::cli::types::write_ports::WriteChanges;

const LIST: &str = "list.txt";
const MODE: u32 = 0o600;

impl WriteController for WriteControllerImpl {
    fn run(&self, input: &WriteInput, changes: &mut WriteChanges) -> Result<(), CommandError> {
        if input.text.is_empty() {
            return Err(CommandError::refused(format!("the memo {:?} has no text", input.title)));
        }

        let path = format!("{}.txt", input.title);
        let memo = self.reads.read_file_in_memo_dir(ReadFile { path: path.clone() })?;
        changes.write_file_in_memo_dir(WriteFile {
            path,
            mode: MODE,
            content: memo_of(input).into_bytes(),
            known: memo,
        });

        let path = LIST.to_string();
        let list = self.reads.read_file_in_memo_dir(ReadFile { path: path.clone() })?;
        changes.write_file_in_memo_dir(WriteFile {
            path,
            mode: MODE,
            content: list_with(list.as_ref(), &input.title)?.into_bytes(),
            known: list,
        });

        Ok(())
    }
}

fn list_with(list: Option<&FileContent>, title: &str) -> Result<String, CommandError> {
    let content = list.map_or_else(Vec::new, |file| file.content.clone());
    let mut list =
        String::from_utf8(content).map_err(|source| CommandError::failed("reading the list of memos", source))?;

    if !list.lines().any(|line| line == title) {
        list.push_str(title);
        list.push('\n');
    }

    Ok(list)
}

fn memo_of(input: &WriteInput) -> String {
    let text = match input.mood {
        Mood::Calm => input.text.clone(),
        Mood::Loud => input.text.to_uppercase(),
    };

    format!("{text}\ntags: {}\ntoken: {}\n", input.tags.join(" "), input.api_token)
}

#[cfg(test)]
mod tests {
    use std::path::PathBuf;
    use std::sync::Arc;

    use super::*;
    use crate::cli::controller::changes::{ChangesController, StateController};
    use crate::cli::controller::changes_run::StateControllerImpl;
    use crate::cli::controller::write_impl::{WriteChangesControllerImpl, WriteControllerPorts};
    use crate::cli::port::failure::Cause;
    use crate::cli::port::run::{MockCheckedRun, MockRun, RunError};
    use crate::cli::port::write_reads::MockWriteReads;
    use crate::cli::types::run::RunReport;
    use crate::cli::types::write_ports::WriteSettings;

    fn input(text: &str) -> WriteInput {
        WriteInput {
            api_token: "typed-secret".to_string(),
            mood: Mood::Loud,
            tags: Vec::new(),
            text: text.to_string(),
            title: "today".to_string(),
        }
    }

    fn write(run: MockRun) -> WriteChangesControllerImpl {
        let mut reads = MockWriteReads::new();
        reads.expect_read_file_in_memo_dir().returning(|_| Ok(None));

        WriteChangesControllerImpl::new(
            Arc::new(WriteControllerImpl::new(WriteControllerPorts { reads: Arc::new(reads) })),
            Arc::new(run),
            WriteSettings {
                memo_dir: PathBuf::from("/memos"),
            },
        )
    }

    #[test]
    fn a_refusal_of_the_controller_never_reaches_the_run() {
        let error = write(MockRun::new()).check(&input("")).err().unwrap();

        assert_eq!(error.to_string(), "Nothing changed");
    }

    #[test]
    fn a_run_that_went_back_names_each_file_that_stayed() {
        let mut run = MockRun::new();
        run.expect_check().withf(|list| list.len() == 2).returning(|_| {
            let mut checked = MockCheckedRun::new();
            checked.expect_perform().returning(|| {
                Err(RunError::WentBack {
                    report: RunReport {
                        kept: vec!["today.txt stays".to_string()],
                        ..RunReport::default()
                    },
                    source: Cause::new("writing"),
                })
            });
            Ok(Box::new(checked))
        });

        let error = write(run).check(&input("a")).unwrap().perform().unwrap_err();

        assert_eq!((error.to_string(), error.kept), ("Nothing changed".to_string(), vec!["today.txt stays".to_string()]));
    }

    #[test]
    fn a_run_that_stopped_is_not_complete() {
        let mut run = MockRun::new();
        run.expect_recover().returning(|| {
            Err(RunError::Stopped {
                source: Cause::new("writing"),
            })
        });

        let error = StateControllerImpl::new(Arc::new(run)).recover().unwrap_err();

        assert_eq!(error.to_string(), "The run is not complete");
    }

    #[test]
    fn the_debug_text_of_the_input_hides_the_token() {
        let text = format!("{:?}", input("a"));

        assert!(text.contains("api_token: hidden") && !text.contains("typed-secret"), "{text}");
    }
}
