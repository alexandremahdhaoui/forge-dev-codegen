use crate::controller::{ControllerError, NoteController, NoteControllerImpl};
use crate::types::note::Note;
use crate::types::note_ports::NoteChanges;
use crate::types::note_title::NoteTitle;
use crate::types::run::{ReadFile, WriteFile};
use crate::util::first_line::first_line;

impl NoteController for NoteControllerImpl {
    fn read(&self, input: NoteTitle) -> Result<Note, ControllerError> {
        let path = input.title.clone();
        let file = self
            .reads
            .read_file_in_note_dir(ReadFile { path })?
            .ok_or_else(|| ControllerError::note_is_unknown(&input.title))?;

        Ok(Note {
            title: input.title,
            text: first_line(&String::from_utf8_lossy(&file.content)).to_string(),
        })
    }

    fn write(&self, input: Note, changes: &mut NoteChanges) -> Result<(), ControllerError> {
        let known = self.reads.read_file_in_note_dir(ReadFile {
            path: input.title.clone(),
        })?;

        changes.write_file_in_note_dir(WriteFile {
            path: input.title,
            mode: 0o600,
            content: input.text.into_bytes(),
            known,
        });

        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use std::path::PathBuf;
    use std::sync::Arc;

    use super::*;
    use crate::controller::changes::ChangesController;
    use crate::controller::{NoteControllerPorts, NoteWriteChangesImpl};
    use crate::port::note_reads::MockNoteReads;
    use crate::port::run::{MockCheckedRun, MockRun};
    use crate::types::note_ports::NoteSettings;
    use crate::types::run::RunReport;

    #[test]
    fn the_changes_of_the_controller_reach_the_run() {
        let mut reads = MockNoteReads::new();
        reads.expect_read_file_in_note_dir().returning(|_| Ok(None));

        let mut run = MockRun::new();
        run.expect_check().withf(|list| list.len() == 1).returning(|_| {
            let mut checked = MockCheckedRun::new();
            checked.expect_perform().returning(|| Ok(RunReport::default()));

            Ok(Box::new(checked))
        });

        let changes = NoteWriteChangesImpl::new(
            Arc::new(NoteControllerImpl::new(NoteControllerPorts { reads: Arc::new(reads) })),
            Arc::new(run),
            NoteSettings {
                note_dir: PathBuf::from("/notes"),
            },
        );
        let note = Note {
            title: "today".to_string(),
            text: "rain".to_string(),
        };

        assert!(changes.check(&note).unwrap().perform().unwrap().is_empty());
    }
}
