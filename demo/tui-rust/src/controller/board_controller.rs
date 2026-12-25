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
use crate::types::frame::Frame;
use crate::types::key::Key;
use crate::types::key_press::KeyPress;
use crate::types::line::Line;
use crate::types::run::ReadFile;
use crate::types::step::Step;
use crate::types::tick::Tick;

const PLAYER: char = '@';
const FIRST_BOARD: &str = "first.txt";

impl BoardMethods for BoardControllerImpl {
    fn enter(&self, _: &BoardPorts, input: Line) -> Result<Step, ControllerError> {
        Ok(shown(with_message(input.frame, &input.text)))
    }

    fn press(&self, _: &BoardPorts, input: KeyPress) -> Result<Step, ControllerError> {
        let frame = input.frame;

        Ok(match input.key {
            Key::Left => shown(moved(frame, -1, 0)),
            Key::Right => shown(moved(frame, 1, 0)),
            Key::Up => shown(moved(frame, 0, -1)),
            Key::Down => shown(moved(frame, 0, 1)),
            Key::Act => shown(with_message(frame, "you act")),
            Key::EndTurn => shown(with_message(frame, "the turn ends")),
            Key::Quit => Step { frame, ends: true },
        })
    }

    fn tick(&self, ports: &BoardPorts, input: Tick) -> Result<Step, ControllerError> {
        let mut frame = input.frame;

        if place_of_the_player(&frame.rows).is_some() {
            return Ok(shown(frame));
        }

        let path = FIRST_BOARD.to_string();
        if let Some(file) = ports.reads.read_file_in_board_dir(ReadFile { path })? {
            frame.rows = String::from_utf8_lossy(&file.content).lines().map(str::to_string).collect();
        }

        if frame.rows.iter().all(String::is_empty) {
            return Err(ControllerError::board_is_too_small());
        }

        let (x, y) = place_of_the_player(&frame.rows).unwrap_or_default();

        Ok(shown(with_player_at(frame, x, y)))
    }
}

fn shown(frame: Frame) -> Step {
    Step { frame, ends: false }
}

fn with_message(frame: Frame, message: &str) -> Frame {
    Frame {
        message: message.to_string(),
        ..frame
    }
}

fn place_of_the_player(rows: &[String]) -> Option<(usize, usize)> {
    rows.iter()
        .enumerate()
        .find_map(|(y, row)| row.chars().position(|letter| letter == PLAYER).map(|x| (x, y)))
}

fn moved(frame: Frame, right: isize, down: isize) -> Frame {
    let (x, y) = place_of_the_player(&frame.rows).unwrap_or_default();
    let below = y.saturating_add_signed(down).min(frame.rows.len().saturating_sub(1));
    let width = frame.rows.get(below).map_or(0, |row| row.chars().count());

    with_player_at(frame, x.saturating_add_signed(right).min(width.saturating_sub(1)), below)
}

fn with_player_at(frame: Frame, x: usize, y: usize) -> Frame {
    let rows = frame.rows.iter().enumerate().map(|(at, row)| {
        row.chars()
            .enumerate()
            .map(|(column, letter)| match letter {
                _ if (column, at) == (x, y) => PLAYER,
                PLAYER => ' ',
                other => other,
            })
            .collect()
    });

    Frame {
        rows: rows.collect(),
        status: format!("@ at {x},{y}"),
        ..frame
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::Arc;

    use crate::controller::{BoardController, BoardControllerPorts, BoardControllerWithPorts};
    use crate::port::board_reads::MockBoardReads;
    use crate::types::run::FileContent;

    fn board(rows: &[&str]) -> Frame {
        Frame {
            rows: rows.iter().map(ToString::to_string).collect(),
            status: String::new(),
            message: String::new(),
        }
    }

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
        controller_with(None)
    }

    fn after(rows: &[&str], key: Key) -> Step {
        let frame = board(rows);

        controller().press(KeyPress { frame, key }).unwrap()
    }

    #[test]
    fn the_first_tick_places_the_at_sign_at_the_top_left() {
        let step = controller().tick(Tick { frame: board(&["  ", "  "]) }).unwrap();

        assert_eq!(step.frame.rows, ["@ ", "  "]);
        assert_eq!(step.frame.status, "@ at 0,0");
        assert!(!step.ends);
    }

    #[test]
    fn the_first_tick_shows_the_board_of_the_file() {
        for (text, rows, status) in [
            ("..\n.@\n", ["..", ".@"], "@ at 1,1"),
            ("..\n..\n", ["@.", ".."], "@ at 0,0"),
        ] {
            let step = controller_with(Some(text)).tick(Tick { frame: board(&["  ", "  "]) }).unwrap();

            assert_eq!(step.frame.rows, rows);
            assert_eq!(step.frame.status, status);
        }
    }

    #[test]
    fn an_empty_file_is_a_board_without_a_cell() {
        assert!(controller_with(Some("")).tick(Tick { frame: board(&["  "]) }).is_err());
    }

    #[test]
    fn a_later_tick_keeps_the_at_sign_where_it_is_and_reads_no_file() {
        let step = BoardControllerWithPorts::new(BoardControllerPorts { reads: Arc::new(MockBoardReads::new()) }).tick(Tick { frame: board(&["  ", " @"]) }).unwrap();

        assert_eq!(step.frame.rows, ["  ", " @"]);
    }

    #[test]
    fn a_board_without_a_cell_is_refused() {
        for rows in [&[][..], &["", ""][..]] {
            assert!(controller().tick(Tick { frame: board(rows) }).is_err());
        }
    }

    #[test]
    fn each_direction_moves_the_at_sign_by_one_cell() {
        let start = ["   ", " @ ", "   "];

        for (key, rows, status) in [
            (Key::Left, ["   ", "@  ", "   "], "@ at 0,1"),
            (Key::Right, ["   ", "  @", "   "], "@ at 2,1"),
            (Key::Up, [" @ ", "   ", "   "], "@ at 1,0"),
            (Key::Down, ["   ", "   ", " @ "], "@ at 1,2"),
        ] {
            let frame = after(&start, key).frame;

            assert_eq!(frame.rows, rows);
            assert_eq!(frame.status, status);
        }
    }

    #[test]
    fn a_move_past_the_edge_keeps_the_at_sign_on_the_edge() {
        for (rows, keys) in [
            (["@ ", "  "], [Key::Left, Key::Up]),
            (["  ", " @"], [Key::Right, Key::Down]),
        ] {
            for key in keys {
                assert_eq!(after(&rows, key).frame.rows, rows);
            }
        }
    }

    #[test]
    fn only_the_quit_key_ends_the_program() {
        assert!(after(&["@ "], Key::Quit).ends);
        assert!(!after(&["@ "], Key::Act).ends);
    }

    #[test]
    fn act_and_end_turn_write_the_message_and_leave_the_board_alone() {
        for (key, message) in [(Key::Act, "you act"), (Key::EndTurn, "the turn ends")] {
            let frame = after(&["@ "], key).frame;

            assert_eq!((frame.rows, frame.message.as_str()), (vec!["@ ".to_string()], message));
        }
    }

    #[test]
    fn a_line_becomes_the_message() {
        let text = "hello there".to_string();
        let step = controller().enter(Line { frame: board(&["@ "]), text }).unwrap();

        assert_eq!(step.frame.message, "hello there");
    }
}
