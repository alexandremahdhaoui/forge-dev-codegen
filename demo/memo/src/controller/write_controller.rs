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

use crate::controller::{ControllerError, WriteControllerImpl, WriteMethods, WritePorts};
use crate::types::draft::Draft;
use crate::types::mood::Mood;
use crate::types::run::{FileContent, ReadFile, WriteFile};
use crate::types::write_ports::WriteChanges;

const LIST: &str = "list.txt";
const MODE: u32 = 0o600;

impl WriteMethods for WriteControllerImpl {
    fn save(&self, ports: &WritePorts, input: Draft, changes: &mut WriteChanges) -> Result<(), ControllerError> {
        if input.text.is_empty() {
            return Err(ControllerError::memo_has_no_text(&input.title));
        }

        let path = format!("{}.txt", input.title);
        let memo = ports.reads.read_file_in_memo_dir(ReadFile { path: path.clone() })?;
        changes.write_file_in_memo_dir(WriteFile {
            path,
            mode: MODE,
            content: memo_of(&input).into_bytes(),
            known: memo,
        });

        let path = LIST.to_string();
        let list = ports.reads.read_file_in_memo_dir(ReadFile { path: path.clone() })?;
        changes.write_file_in_memo_dir(WriteFile {
            path,
            mode: MODE,
            content: list_with(list.as_ref(), &input.title),
            known: list,
        });

        Ok(())
    }
}

fn list_with(list: Option<&FileContent>, title: &str) -> Vec<u8> {
    let mut list = list.map_or_else(Vec::new, |file| file.content.clone());

    if !list.split(|byte| *byte == b'\n').any(|line| line == title.as_bytes()) {
        list.extend(title.bytes());
        list.push(b'\n');
    }

    list
}

fn memo_of(input: &Draft) -> String {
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
    use crate::controller::changes::{ChangesController, StateController};
    use crate::controller::changes_run::StateControllerImpl;
    use crate::controller::{WriteControllerPorts, WriteControllerWithPorts, WriteSaveChangesImpl};
    use crate::port::failure::Cause;
    use crate::port::run::{MockCheckedRun, MockRun, RunError};
    use crate::port::write_reads::MockWriteReads;
    use crate::types::run::RunReport;
    use crate::types::write_ports::WriteSettings;

    fn input(text: &str) -> Draft {
        Draft {
            api_token: "typed-secret".to_string(),
            mood: Mood::Loud,
            tags: Vec::new(),
            text: text.to_string(),
            title: "today".to_string(),
        }
    }

    fn write(run: MockRun) -> WriteSaveChangesImpl {
        let mut reads = MockWriteReads::new();
        reads.expect_read_file_in_memo_dir().returning(|_| Ok(None));

        WriteSaveChangesImpl::new(
            Arc::new(WriteControllerWithPorts::new(WriteControllerPorts { reads: Arc::new(reads) })),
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

        let cause = error.source.to_string();

        assert_eq!((error.result, cause.as_str()), ("Stopped", "all changes were undone except in the kept files"));
        assert_eq!(error.kept, vec!["today.txt stays".to_string()]);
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

        assert_eq!(error.to_string(), "The command stopped before its end");
    }

    #[test]
    fn the_debug_text_of_the_input_hides_the_token() {
        let text = format!("{:?}", input("a"));

        assert!(text.contains("api_token: hidden") && !text.contains("typed-secret"), "{text}");
    }
}
