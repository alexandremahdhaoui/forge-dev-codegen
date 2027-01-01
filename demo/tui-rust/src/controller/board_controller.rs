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

use crate::controller::{BoardControllerImpl, BoardMethods, BoardPorts, ControllerError};
use crate::types::applied::Applied;
use crate::types::board_state::BoardState;
use crate::types::edited_directory::EditedDirectory;
use crate::types::edited_file::EditedFile;
use crate::types::frame::Frame;
use crate::types::key::Key;
use crate::types::key_help::KeyHelp;
use crate::types::key_press::KeyPress;
use crate::types::line::Line;
use crate::types::part::Part;
use crate::types::run::ReadFile;
use crate::types::start::Start;
use crate::types::step::Step;
use crate::types::style::Style;
use crate::types::tick::Tick;
use crate::types::typed::Typed;

const PLAYER: char = '@';
const FIRST_BOARD: &str = "first.txt";
const NOTES: &str = "notes.txt";
const EMPTY_ROW: &str = "            ";
const NUMBER_OF_EMPTY_ROWS: usize = 6;

impl BoardMethods for BoardControllerImpl {
    fn begin(&self, ports: &BoardPorts, input: Start) -> Result<Step, ControllerError> {
        let mut rows = input.rows;

        if rows.is_empty() {
            let path = FIRST_BOARD.to_string();
            let file = ports.reads.read_file_in_board_dir(ReadFile { path })?;

            rows = file.map_or_else(
                || vec![EMPTY_ROW.to_string(); NUMBER_OF_EMPTY_ROWS],
                |file| String::from_utf8_lossy(&file.content).lines().map(str::to_string).collect(),
            );
        }

        if rows.iter().all(String::is_empty) {
            return Err(ControllerError::board_is_too_small());
        }

        let (x, y) = place_of_the_player(&rows).unwrap_or_default();

        Ok(shown(BoardState {
            is_typing: false,
            message: part("", Style::Plain),
            rows: with_player_at(&rows, x, y),
            title: input.title,
        }))
    }

    fn enter(&self, _: &BoardPorts, input: Typed) -> Result<Step, ControllerError> {
        Ok(shown(BoardState {
            is_typing: false,
            message: part(input.text, Style::Good),
            ..input.state
        }))
    }

    fn press(&self, _: &BoardPorts, input: KeyPress) -> Result<Step, ControllerError> {
        let state = input.state;

        Ok(match input.key {
            Key::Left => shown(moved(state, -1, 0)),
            Key::Right => shown(moved(state, 1, 0)),
            Key::Up => shown(moved(state, 0, -1)),
            Key::Down => shown(moved(state, 0, 1)),
            Key::Act => shown(with_message(state, "you act", Style::Good)),
            Key::EndTurn => shown(with_message(state, "the turn ends", Style::Warning)),
            Key::Write => shown(BoardState { is_typing: true, ..state }),
            Key::Back => shown(BoardState { is_typing: false, ..state }),
            Key::Edit => Step {
                edits: Some(EditedFile {
                    directory: EditedDirectory::BoardDir,
                    path: NOTES.to_string(),
                }),
                ..shown(state)
            },
            Key::Save => Step {
                applies: Some(Start {
                    rows: state.rows.clone(),
                    title: state.title.clone(),
                }),
                ..shown(state)
            },
            Key::Quit => Step {
                ends: true,
                ..shown(state)
            },
        })
    }

    fn tick(&self, _: &BoardPorts, input: Tick) -> Result<Step, ControllerError> {
        Ok(shown(match input.applied {
            Some(Applied::Performed) => with_message(input.state, "the board is saved", Style::Good),
            Some(Applied::Declined) => with_message(input.state, "nothing is saved", Style::Warning),
            Some(Applied::Failed) => with_message(input.state, "the board is not saved", Style::Bad),
            None => input.state,
        }))
    }
}

fn part(text: impl Into<String>, style: Style) -> Part {
    Part {
        text: text.into(),
        style,
    }
}

fn shown(state: BoardState) -> Step {
    let (x, y) = place_of_the_player(&state.rows).unwrap_or_default();
    let message = match state.is_typing {
        true => part("> ", Style::Strong),
        false => state.message.clone(),
    };
    let below = [
        vec![part(format!("@ at {x},{y}"), Style::Quiet)],
        vec![message],
        vec![part("title ", Style::Quiet), part(state.title.as_str(), Style::Plain)],
    ];
    let selected = if state.is_typing { state.rows.len() + 1 } else { y };
    let lines = state.rows.iter().map(|row| parts_of(row)).chain(below);

    Step {
        frame: Frame {
            lines: lines.map(|parts| Line { parts }).collect(),
            selected: i64::try_from(selected).unwrap_or(i64::MAX),
            keys: keys_while(state.is_typing),
            input: state.is_typing.then(String::new),
        },
        state,
        ends: false,
        edits: None,
        applies: None,
    }
}

fn parts_of(row: &str) -> Vec<Part> {
    match row.split_once(PLAYER) {
        Some((before, after)) => vec![
            part(before, Style::Plain),
            part(PLAYER, Style::Strong),
            part(after, Style::Plain),
        ],
        None => vec![part(row, Style::Plain)],
    }
}

fn keys_while(is_typing: bool) -> Vec<KeyHelp> {
    let keys: &[(&str, &str)] = match is_typing {
        true => &[("enter", "keep"), ("esc", "back")],
        false => &[("hjkl", "move"), ("enter", "write"), ("e", "edit"), ("s", "save"), ("q", "quit")],
    };

    keys.iter()
        .map(|(key, description)| KeyHelp {
            key: key.to_string(),
            description: description.to_string(),
        })
        .collect()
}

fn with_message(state: BoardState, message: &str, style: Style) -> BoardState {
    BoardState {
        message: part(message, style),
        ..state
    }
}

fn place_of_the_player(rows: &[String]) -> Option<(usize, usize)> {
    rows.iter()
        .enumerate()
        .find_map(|(y, row)| row.chars().position(|letter| letter == PLAYER).map(|x| (x, y)))
}

fn moved(state: BoardState, right: isize, down: isize) -> BoardState {
    let (x, y) = place_of_the_player(&state.rows).unwrap_or_default();
    let below = y.saturating_add_signed(down).min(state.rows.len().saturating_sub(1));
    let width = state.rows.get(below).map_or(0, |row| row.chars().count());
    let x = x.saturating_add_signed(right).min(width.saturating_sub(1));

    BoardState {
        rows: with_player_at(&state.rows, x, below),
        ..state
    }
}

fn with_player_at(rows: &[String], x: usize, y: usize) -> Vec<String> {
    let rows = rows.iter().enumerate().map(|(at, row)| {
        row.chars()
            .enumerate()
            .map(|(column, letter)| match letter {
                _ if (column, at) == (x, y) => PLAYER,
                PLAYER => ' ',
                other => other,
            })
            .collect()
    });

    rows.collect()
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::Arc;

    use crate::controller::{BoardController, BoardControllerPorts, BoardControllerWithPorts};
    use crate::port::board_reads::MockBoardReads;
    use crate::types::run::FileContent;

    fn controller_with(first_board: Option<&str>) -> BoardControllerWithPorts {
        let mut reads = MockBoardReads::new();
        let file = first_board.map(|text| FileContent {
            mode: 0o644,
            content: text.as_bytes().to_vec(),
        });
        reads
            .expect_read_file_in_board_dir()
            .withf(|request| request.path == "first.txt")
            .returning(move |_| Ok(file.clone()));

        BoardControllerWithPorts::new(BoardControllerPorts { reads: Arc::new(reads) })
    }

    fn controller() -> BoardControllerWithPorts {
        BoardControllerWithPorts::new(BoardControllerPorts {
            reads: Arc::new(MockBoardReads::new()),
        })
    }

    fn start(rows: &[&str]) -> Start {
        Start {
            rows: rows.iter().map(ToString::to_string).collect(),
            title: "first board".to_string(),
        }
    }

    fn after(rows: &[&str], keys: &[Key]) -> Step {
        let first = controller().begin(start(rows)).unwrap();

        keys.iter().fold(first, |step, key| {
            let state = step.state;

            controller().press(KeyPress { key: *key, state }).unwrap()
        })
    }

    fn texts(step: &Step) -> Vec<String> {
        let text_of = |line: &Line| line.parts.iter().map(|part| part.text.as_str()).collect();

        step.frame.lines.iter().map(text_of).collect()
    }

    #[test]
    fn the_first_frame_places_the_at_sign_at_the_top_left() {
        let step = controller().begin(start(&["  ", "  "])).unwrap();

        assert_eq!(texts(&step), ["@ ", "  ", "@ at 0,0", "", "title first board"]);
        assert!(!step.ends);
    }

    #[test]
    fn the_first_frame_shows_the_board_of_the_file_without_rows_in_the_command() {
        for (file, rows) in [
            (Some("..\n.@\n"), vec!["..", ".@"]),
            (Some("..\n..\n"), vec!["@.", ".."]),
            (None, vec!["@           ", EMPTY_ROW, EMPTY_ROW, EMPTY_ROW, EMPTY_ROW, EMPTY_ROW]),
        ] {
            let step = controller_with(file).begin(start(&[])).unwrap();

            assert_eq!(texts(&step)[..rows.len()], rows);
        }
    }

    #[test]
    fn a_board_without_a_cell_is_refused() {
        assert!(controller_with(Some("")).begin(start(&[])).is_err());
        assert!(controller().begin(start(&["", ""])).is_err());
    }

    #[test]
    fn a_tick_without_changes_changes_nothing() {
        let step = after(&["  ", " @"], &[Key::Act]);
        let state = step.state.clone();

        assert_eq!(controller().tick(Tick { applied: None, state }).unwrap(), step);
    }

    #[test]
    fn a_tick_after_the_changes_tells_their_result() {
        for (applied, message) in [
            (Applied::Performed, part("the board is saved", Style::Good)),
            (Applied::Declined, part("nothing is saved", Style::Warning)),
            (Applied::Failed, part("the board is not saved", Style::Bad)),
        ] {
            let state = after(&["@ "], &[]).state;
            let applied = Some(applied);
            let step = controller().tick(Tick { applied, state }).unwrap();

            assert_eq!(step.frame.lines[2].parts, [message]);
        }
    }

    #[test]
    fn each_direction_moves_the_at_sign_by_one_cell_and_selects_its_row() {
        let first = ["   ", " @ ", "   "];

        for (key, rows, status, selected) in [
            (Key::Left, ["   ", "@  ", "   "], "@ at 0,1", 1),
            (Key::Right, ["   ", "  @", "   "], "@ at 2,1", 1),
            (Key::Up, [" @ ", "   ", "   "], "@ at 1,0", 0),
            (Key::Down, ["   ", "   ", " @ "], "@ at 1,2", 2),
        ] {
            let step = after(&first, &[key]);

            assert_eq!(texts(&step)[..3], rows);
            assert_eq!(texts(&step)[3], status);
            assert_eq!(step.frame.selected, selected);
        }
    }

    #[test]
    fn a_move_past_the_edge_keeps_the_at_sign_on_the_edge() {
        for (rows, keys) in [
            (["@ ", "  "], [Key::Left, Key::Up]),
            (["  ", " @"], [Key::Right, Key::Down]),
        ] {
            for key in keys {
                assert_eq!(texts(&after(&rows, &[key]))[..2], rows);
            }
        }
    }

    #[test]
    fn only_the_quit_key_ends_the_program() {
        assert!(after(&["@ "], &[Key::Quit]).ends);
        assert!(!after(&["@ "], &[Key::Act]).ends);
    }

    #[test]
    fn act_and_end_turn_write_the_message_in_another_style_and_leave_the_board_alone() {
        for (key, message) in [
            (Key::Act, part("you act", Style::Good)),
            (Key::EndTurn, part("the turn ends", Style::Warning)),
        ] {
            let step = after(&["@ "], &[key]);

            assert_eq!(texts(&step)[0], "@ ");
            assert_eq!(step.frame.lines[2].parts, [message]);
        }
    }

    #[test]
    fn the_write_key_selects_the_message_for_the_typed_text_and_back_shows_the_old_message() {
        let typing = after(&["@ "], &[Key::Act, Key::Write]);
        let back = after(&["@ "], &[Key::Act, Key::Write, Key::Back]);

        assert_eq!(typing.frame.input.as_deref(), Some(""));
        assert_eq!(typing.frame.selected, 2);
        assert_eq!(back.frame.input, None);
        assert_eq!(texts(&back)[2], "you act");
    }

    #[test]
    fn a_typed_text_becomes_the_message() {
        let state = after(&["@ "], &[Key::Write]).state;
        let text = "hello there".to_string();
        let step = controller().enter(Typed { state, text }).unwrap();

        assert_eq!(texts(&step)[2], "hello there");
        assert_eq!(step.frame.input, None);
    }

    #[test]
    fn edit_names_the_file_of_the_notes_and_save_hands_over_the_board() {
        let notes = EditedFile {
            directory: EditedDirectory::BoardDir,
            path: "notes.txt".to_string(),
        };

        assert_eq!(after(&["@ "], &[Key::Edit]).edits, Some(notes));
        assert_eq!(after(&["@ "], &[Key::Right, Key::Save]).applies, Some(start(&[" @"])));
    }
}
