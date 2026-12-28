use std::collections::BTreeMap;

use crate::controller::{ControllerError, NoteControllerImpl, NoteMethods, NotePorts, NoteReadOnlyPorts};
use crate::types::draft::Draft;
use crate::types::line::Line;
use crate::types::mood::Mood;
use crate::types::note::Note;
use crate::types::note_ports::NoteChanges;
use crate::types::run::{ReadFile, RunProgram, Variable, WriteFile};
use crate::types::title::Title;

const MODE: u32 = 0o644;

impl NoteMethods for NoteControllerImpl {
    fn lines(&self, ports: &NoteReadOnlyPorts, input: Title) -> Result<Vec<Line>, ControllerError> {
        let lines = lines_of(ports, &input.title)?.into_iter();

        Ok(lines.zip(1..).map(|(text, line)| Line { line, text }).collect())
    }

    fn open(&self, ports: &NotePorts, input: Title, changes: &mut NoteChanges) -> Result<(), ControllerError> {
        lines_of(&ports.read_only(), &input.title)?;

        changes.run_program_editor_program(RunProgram {
            arguments: vec!["-n".to_string(), format!("notes/{}.txt", input.title)],
            environment: vec![Variable {
                name: "DESK_NOTE".to_string(),
                value: input.title,
            }],
        });

        Ok(())
    }

    fn show(&self, ports: &NoteReadOnlyPorts, input: Title) -> Result<Note, ControllerError> {
        let lines = lines_of(ports, &input.title)?;
        let facts: BTreeMap<&str, &str> = lines.iter().filter_map(|line| line.split_once(": ")).collect();
        let fact = |name: &str| facts.get(name).copied().unwrap_or_default().to_string();
        let mood = if fact("mood") == "calm" { Mood::Calm } else { Mood::VeryLoud };

        Ok(Note {
            by_mood: BTreeMap::from([("now".to_string(), mood)]),
            hint: lines.last().cloned(),
            importance: fact("importance").parse().unwrap_or_default(),
            mood,
            pin: fact("pin"),
            related: vec![Title {
                title: "other".to_string(),
            }],
            tags: fact("tags").split_whitespace().map(str::to_string).collect(),
            title: input.title,
            written_at: fact("written"),
        })
    }

    fn write(&self, ports: &NotePorts, input: Draft, changes: &mut NoteChanges) -> Result<(), ControllerError> {
        if input.text.is_empty() {
            return Err(ControllerError::note_is_empty(&input.title));
        }

        let path = format!("{}.txt", input.title);
        let known = ports.reads.read_file_in_note_dir(ReadFile { path: path.clone() })?;

        let mut lines = vec![
            format!("written: {}", ports.clock.now()?),
            format!("mood: {}", input.mood.as_str()),
            format!("importance: {}", input.importance),
            format!("remind: {}", input.remind_after),
            format!("pin: {}", input.pin),
            format!("tags: {}", input.tags.join(" ")),
        ];
        lines.extend(input.labels.iter().map(|(name, value)| format!("{name}={value}")));
        lines.extend([input.text, String::new()]);

        changes.write_file_in_note_dir(WriteFile {
            path,
            mode: MODE,
            content: lines.join("\n").into_bytes(),
            known,
        });

        Ok(())
    }
}

fn lines_of(ports: &NoteReadOnlyPorts, title: &str) -> Result<Vec<String>, ControllerError> {
    let path = format!("{title}.txt");

    let Some(file) = ports.reads.read_file_in_note_dir(ReadFile { path })? else {
        return Err(ControllerError::note_is_unknown(title));
    };

    Ok(String::from_utf8_lossy(&file.content).lines().map(str::to_string).collect())
}
