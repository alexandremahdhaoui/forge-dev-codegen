use std::sync::mpsc::Receiver;

use crate::controller::{ControllerError, NoteController, NoteControllerImpl};
use crate::types::find_note::FindNote;
use crate::types::list_notes::ListNotes;
use crate::types::note::Note;
use crate::types::note_event::NoteEvent;
use crate::types::refusal::Refusal;
use crate::types::subject::Subject;
use crate::types::watch_notes::WatchNotes;
use crate::types::write_note::WriteNote;

impl NoteController for NoteControllerImpl {
    fn remove(&self, subject: Subject, input: FindNote) -> Result<(), ControllerError> {
        if self.find(input.clone())?.author != subject.id {
            return Err(ControllerError::note_is_of_another());
        }

        Ok(self.note_store.delete(&input.id)?)
    }

    fn find(&self, input: FindNote) -> Result<Note, ControllerError> {
        self.note_store
            .get(&input.id)?
            .ok_or_else(|| ControllerError::note_is_unknown(&input.id))
    }

    fn list(&self, input: ListNotes) -> Result<Vec<Note>, ControllerError> {
        Ok(self
            .note_store
            .page_by_author(&input.author, input.after, input.limit)?)
    }

    fn refuse(&self, input: Refusal) -> Result<(), ControllerError> {
        Err(match input.reason.as_str() {
            "invalid" => ControllerError::reason_is_invalid(),
            "stale" => ControllerError::reason_is_stale(),
            "many" => ControllerError::reasons_are_too_many(),
            "other" => ControllerError::note_is_of_another(),
            _ => ControllerError::reason_is_missing(),
        })
    }

    fn watch(&self, _subject: Subject, input: WatchNotes) -> Result<Receiver<NoteEvent>, ControllerError> {
        Ok(self.note_event_subscribe.subscribe(&input.author)?)
    }

    fn write(&self, subject: Subject, input: WriteNote) -> Result<Note, ControllerError> {
        let note = Note {
            id: format!("{}-{}", subject.id, input.text),
            author: subject.id,
            links: input.links,
            text: input.text,
            pages: input.pages.unwrap_or(1),
            tone: input.tone,
        };

        self.note_store.put(note.clone())?;

        Ok(note)
    }
}
