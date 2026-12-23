use crate::tui::controller::{BoardController, BoardControllerError, BoardControllerImpl};
use crate::tui::types::frame::{Frame, Step};
use crate::tui::types::key::Key;

const PLAYER: char = '@';

impl BoardController for BoardControllerImpl {
    fn on_key(&self, frame: &Frame, key: Key) -> Result<Step, BoardControllerError> {
        let (dx, dy) = match key {
            Key::Left => (-1, 0),
            Key::Right => (1, 0),
            Key::Up => (0, -1),
            Key::Down => (0, 1),
            Key::Act => return Ok(Step::Render(with_message(frame, "you act"))),
            Key::EndTurn => return Ok(Step::Render(with_message(frame, "the turn ends"))),
            Key::Quit => return Ok(Step::Quit),
        };

        Ok(Step::Render(moved(frame, dx, dy)))
    }

    fn on_line(&self, frame: &Frame, line: &str) -> Result<Step, BoardControllerError> {
        Ok(Step::Render(with_message(frame, line)))
    }

    fn on_tick(&self, frame: &Frame) -> Result<Frame, BoardControllerError> {
        if frame.grid.find(PLAYER).is_some() {
            return Ok(frame.clone());
        }

        let mut next = frame.clone();
        next.grid.set(0, 0, PLAYER);
        next.status = status_at(0, 0);

        Ok(next)
    }
}

fn with_message(frame: &Frame, message: &str) -> Frame {
    let mut next = frame.clone();
    next.message = message.to_string();
    next
}

fn moved(frame: &Frame, dx: i32, dy: i32) -> Frame {
    let mut next = frame.clone();
    let (x, y) = next.grid.find(PLAYER).unwrap_or((0, 0));
    let nx = stepped(x, dx, next.grid.width());
    let ny = stepped(y, dy, next.grid.height());

    next.grid.set(x, y, ' ');
    next.grid.set(nx, ny, PLAYER);
    next.status = status_at(nx, ny);

    next
}

fn stepped(at: u16, by: i32, size: u16) -> u16 {
    let last = (i32::from(size) - 1).max(0);
    let landed = (i32::from(at) + by).clamp(0, last);

    u16::try_from(landed).unwrap_or(0)
}

fn status_at(x: u16, y: u16) -> String {
    format!("@ at {x},{y}")
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::tui::controller::BoardControllerPorts;

    const WIDTH: u16 = 20;
    const HEIGHT: u16 = 8;

    fn controller() -> BoardControllerImpl {
        BoardControllerImpl::new(BoardControllerPorts {})
    }

    fn board_with_player_at(x: u16, y: u16) -> Frame {
        let mut frame = Frame::blank(WIDTH, HEIGHT);
        frame.grid.set(x, y, PLAYER);
        frame
    }

    fn rendered(step: Step) -> Frame {
        match step {
            Step::Render(frame) => frame,
            Step::Quit => panic!("the controller quit instead of rendering"),
        }
    }

    #[test]
    fn the_first_tick_places_the_at_sign_at_the_top_left() {
        let frame = controller()
            .on_tick(&Frame::blank(WIDTH, HEIGHT))
            .expect("a frame");

        assert_eq!(frame.grid.find(PLAYER), Some((0, 0)));
        assert_eq!(frame.status, "@ at 0,0");
    }

    #[test]
    fn a_later_tick_keeps_the_at_sign_where_it_is() {
        let frame = controller()
            .on_tick(&board_with_player_at(3, 2))
            .expect("a frame");

        assert_eq!(frame.grid.find(PLAYER), Some((3, 2)));
    }

    #[test]
    fn the_l_key_moves_the_at_sign_one_column_right() {
        let step = controller()
            .on_key(&board_with_player_at(3, 2), Key::Right)
            .expect("a step");

        let frame = rendered(step);

        assert_eq!(frame.grid.find(PLAYER), Some((4, 2)));
        assert_eq!(frame.grid.get(3, 2), Some(' '));
        assert_eq!(frame.status, "@ at 4,2");
    }

    #[test]
    fn the_h_j_and_k_keys_move_the_at_sign_left_down_and_up() {
        let start = board_with_player_at(3, 2);

        let left = rendered(controller().on_key(&start, Key::Left).expect("a step"));
        let down = rendered(controller().on_key(&start, Key::Down).expect("a step"));
        let up = rendered(controller().on_key(&start, Key::Up).expect("a step"));

        assert_eq!(left.grid.find(PLAYER), Some((2, 2)));
        assert_eq!(down.grid.find(PLAYER), Some((3, 3)));
        assert_eq!(up.grid.find(PLAYER), Some((3, 1)));
    }

    #[test]
    fn a_move_past_the_edge_keeps_the_at_sign_on_the_edge() {
        let top_left = board_with_player_at(0, 0);
        let bottom_right = board_with_player_at(WIDTH - 1, HEIGHT - 1);

        let left = rendered(controller().on_key(&top_left, Key::Left).expect("a step"));
        let up = rendered(controller().on_key(&top_left, Key::Up).expect("a step"));
        let right = rendered(
            controller()
                .on_key(&bottom_right, Key::Right)
                .expect("a step"),
        );
        let down = rendered(
            controller()
                .on_key(&bottom_right, Key::Down)
                .expect("a step"),
        );

        assert_eq!(left.grid.find(PLAYER), Some((0, 0)));
        assert_eq!(up.grid.find(PLAYER), Some((0, 0)));
        assert_eq!(right.grid.find(PLAYER), Some((WIDTH - 1, HEIGHT - 1)));
        assert_eq!(down.grid.find(PLAYER), Some((WIDTH - 1, HEIGHT - 1)));
    }

    #[test]
    fn the_q_key_quits() {
        let step = controller()
            .on_key(&board_with_player_at(0, 0), Key::Quit)
            .expect("a step");

        assert_eq!(step, Step::Quit);
    }

    #[test]
    fn the_act_and_end_turn_keys_write_the_message_line_and_leave_the_grid_alone() {
        let start = board_with_player_at(5, 1);

        let acted = rendered(controller().on_key(&start, Key::Act).expect("a step"));
        let ended = rendered(controller().on_key(&start, Key::EndTurn).expect("a step"));

        assert_eq!(acted.message, "you act");
        assert_eq!(ended.message, "the turn ends");
        assert_eq!(acted.grid, start.grid);
        assert_eq!(ended.grid, start.grid);
    }

    #[test]
    fn a_line_entered_with_enter_becomes_the_message_line() {
        let frame = rendered(
            controller()
                .on_line(&board_with_player_at(0, 0), "hello there")
                .expect("a step"),
        );

        assert_eq!(frame.message, "hello there");
    }
}
