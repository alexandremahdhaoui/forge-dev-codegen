use crate::controller::{ControllerError, NoteControllerImpl, NoteMethods, NotePorts};
use crate::types::event_stream::Events;
use crate::types::find_note::FindNote;
use crate::types::list_notes::ListNotes;
use crate::types::note::Note;
use crate::types::note_event::NoteEvent;
use crate::types::refusal::Refusal;
use crate::types::subject::Subject;
use crate::types::watch_notes::WatchNotes;
use crate::types::write_note::WriteNote;

impl NoteMethods for NoteControllerImpl {
    fn remove(&self, ports: &NotePorts, subject: Subject, input: FindNote) -> Result<(), ControllerError> {
        if self.find(ports, input.clone())?.author != subject.id {
            return Err(ControllerError::note_is_of_another());
        }

        Ok(ports.note_store.delete(&input.id)?)
    }

    fn find(&self, ports: &NotePorts, input: FindNote) -> Result<Note, ControllerError> {
        ports
            .note_store
            .get(&input.id)?
            .ok_or_else(|| ControllerError::note_is_unknown(&input.id))
    }

    fn list(&self, ports: &NotePorts, input: ListNotes) -> Result<Vec<Note>, ControllerError> {
        Ok(ports
            .note_store
            .page_by_author(&input.author, input.after, input.limit)?)
    }

    fn refuse(&self, _: &NotePorts, input: Refusal) -> Result<(), ControllerError> {
        Err(match input.reason.as_str() {
            "invalid" => ControllerError::reason_is_invalid(),
            "stale" => ControllerError::reason_is_stale(),
            "many" => ControllerError::reasons_are_too_many(),
            "other" => ControllerError::note_is_of_another(),
            reason if reason.starts_with("crash") => panic!("the first line\nthe second line: {reason}"),
            _ => ControllerError::reason_is_missing(),
        })
    }

    fn watch(&self, ports: &NotePorts, _subject: Subject, input: WatchNotes) -> Result<Events<NoteEvent>, ControllerError> {
        Ok(ports.note_event_subscribe.subscribe(&input.author)?)
    }

    fn write(&self, ports: &NotePorts, subject: Subject, input: WriteNote) -> Result<Note, ControllerError> {
        let note = Note {
            id: format!("{}-{}", subject.id, input.text),
            author: subject.id,
            links: input.links,
            text: input.text,
            pages: input.pages.unwrap_or(1),
            tone: input.tone,
        };

        ports.note_store.put(note.clone())?;

        Ok(note)
    }
}
