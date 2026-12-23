use std::sync::{Arc, Mutex};

use crate::tui::controller::{BoardControllerImpl, BoardControllerPorts};
use crate::tui::driver::tui_driver::{TuiDriver, TuiDriverConfig, TuiDriverError};
use crate::tui::port::keyboard::{KeyboardError, MockKeyboard};
use crate::tui::port::screen::{MockScreen, ScreenError};
use crate::tui::types::frame::{Frame, Prompt};
use crate::tui::types::key::Input;

const PLAYER: char = '@';

fn driver(config: TuiDriverConfig, screen: MockScreen, keyboard: MockKeyboard) -> TuiDriver {
    TuiDriver::new(
        config,
        Arc::new(BoardControllerImpl::new(BoardControllerPorts {})),
        Arc::new(screen),
        Arc::new(keyboard),
    )
}

struct Recording {
    drawn: Arc<Mutex<Vec<(Frame, Prompt)>>>,
    left: Arc<Mutex<u32>>,
}

fn recording_screen() -> (MockScreen, Recording) {
    let drawn: Arc<Mutex<Vec<(Frame, Prompt)>>> = Arc::new(Mutex::new(Vec::new()));
    let left = Arc::new(Mutex::new(0u32));

    let mut screen = MockScreen::new();
    screen.expect_enter().returning(|| Ok(()));

    let seen = drawn.clone();
    screen.expect_draw().returning(move |frame, prompt| {
        seen.lock()
            .expect("the draw log")
            .push((frame.clone(), prompt.clone()));
        Ok(())
    });

    let counted = left.clone();
    screen.expect_leave().returning(move || {
        *counted.lock().expect("the leave count") += 1;
        Ok(())
    });

    (screen, Recording { drawn, left })
}

fn scripted_keyboard(inputs: Vec<Option<Input>>) -> MockKeyboard {
    let mut remaining = inputs;
    remaining.reverse();

    let mut keyboard = MockKeyboard::new();
    keyboard
        .expect_read()
        .returning(move |_| Ok(remaining.pop().flatten()));

    keyboard
}

async fn play(screen: MockScreen, keyboard: MockKeyboard) -> Result<(), TuiDriverError> {
    let mut driver = driver(TuiDriverConfig::default(), screen, keyboard);
    driver.bind().await?;
    driver.announce()?;
    driver.serve().await
}

#[tokio::test]
async fn the_loop_draws_the_first_frame_moves_on_l_and_stops_on_q() {
    let (screen, recording) = recording_screen();
    let keyboard = scripted_keyboard(vec![Some(Input::Char('l')), Some(Input::Char('q'))]);

    play(screen, keyboard).await.expect("a clean exit");

    let drawn = recording.drawn.lock().expect("the draw log");

    assert_eq!(drawn.len(), 2);
    assert_eq!(drawn[0].0.grid.find(PLAYER), Some((0, 0)));
    assert_eq!(drawn[1].0.grid.find(PLAYER), Some((1, 0)));
    assert_eq!(*recording.left.lock().expect("the leave count"), 1);
}

#[tokio::test]
async fn a_tick_with_no_key_redraws_through_the_controller() {
    let (screen, recording) = recording_screen();
    let keyboard = scripted_keyboard(vec![None, Some(Input::Char('q'))]);

    play(screen, keyboard).await.expect("a clean exit");

    assert_eq!(recording.drawn.lock().expect("the draw log").len(), 2);
}

#[tokio::test]
async fn an_arrow_key_moves_like_its_vi_letter() {
    let (screen, recording) = recording_screen();
    let keyboard = scripted_keyboard(vec![Some(Input::Down), Some(Input::Char('q'))]);

    play(screen, keyboard).await.expect("a clean exit");

    let drawn = recording.drawn.lock().expect("the draw log");

    assert_eq!(drawn[1].0.grid.find(PLAYER), Some((0, 1)));
}

#[tokio::test]
async fn enter_opens_a_prompt_and_a_second_enter_hands_the_line_to_the_controller() {
    let (screen, recording) = recording_screen();
    let keyboard = scripted_keyboard(vec![
        Some(Input::Enter),
        Some(Input::Char('h')),
        Some(Input::Char('i')),
        Some(Input::Enter),
        Some(Input::Char('q')),
    ]);

    play(screen, keyboard).await.expect("a clean exit");

    let drawn = recording.drawn.lock().expect("the draw log");

    assert_eq!(drawn[1].1, Prompt::Open(String::new()));
    assert_eq!(drawn[2].1, Prompt::Open("h".to_string()));
    assert_eq!(drawn[3].1, Prompt::Open("hi".to_string()));
    assert_eq!(drawn[4].1, Prompt::Closed);
    assert_eq!(drawn[4].0.message, "hi");
    assert_eq!(drawn[4].0.grid.find(PLAYER), Some((0, 0)));
}

#[tokio::test]
async fn escape_closes_the_prompt_and_backspace_erases_one_character() {
    let (screen, recording) = recording_screen();
    let keyboard = scripted_keyboard(vec![
        Some(Input::Enter),
        Some(Input::Char('a')),
        Some(Input::Backspace),
        Some(Input::Escape),
        Some(Input::Char('q')),
    ]);

    play(screen, keyboard).await.expect("a clean exit");

    let drawn = recording.drawn.lock().expect("the draw log");

    assert_eq!(drawn[2].1, Prompt::Open("a".to_string()));
    assert_eq!(drawn[3].1, Prompt::Open(String::new()));
    assert_eq!(drawn[4].1, Prompt::Closed);
    assert_eq!(drawn[4].0.message, "");
}

#[tokio::test]
async fn an_unbound_key_draws_nothing() {
    let (screen, recording) = recording_screen();
    let keyboard = scripted_keyboard(vec![Some(Input::Char('z')), Some(Input::Char('q'))]);

    play(screen, keyboard).await.expect("a clean exit");

    assert_eq!(recording.drawn.lock().expect("the draw log").len(), 1);
}

#[tokio::test]
async fn control_c_stops_the_loop_and_leaves_the_screen() {
    let (screen, recording) = recording_screen();
    let keyboard = scripted_keyboard(vec![Some(Input::Interrupt)]);

    play(screen, keyboard).await.expect("a clean exit");

    assert_eq!(*recording.left.lock().expect("the leave count"), 1);
}

#[tokio::test]
async fn a_keyboard_error_leaves_the_screen_and_comes_back_as_a_read_error() {
    let (screen, recording) = recording_screen();

    let mut keyboard = MockKeyboard::new();
    keyboard.expect_read().returning(|_| {
        Err(KeyboardError::Read {
            timeout_ms: 100,
            source: "the terminal went away".into(),
        })
    });

    let error = play(screen, keyboard).await.expect_err("a read error");

    assert!(matches!(error, TuiDriverError::Read { tick_ms: 100, .. }));
    assert_eq!(*recording.left.lock().expect("the leave count"), 1);
}

#[tokio::test]
async fn a_screen_that_refuses_to_open_fails_bind_with_the_enter_error() {
    let mut screen = MockScreen::new();
    screen.expect_enter().returning(|| {
        Err(ScreenError::Enter {
            source: "no tty".into(),
        })
    });

    let error = play(screen, MockKeyboard::new())
        .await
        .expect_err("an enter error");

    assert!(matches!(error, TuiDriverError::Enter { .. }));
}

#[tokio::test]
async fn serving_before_bind_is_refused_by_name() {
    let driver = driver(
        TuiDriverConfig::default(),
        MockScreen::new(),
        MockKeyboard::new(),
    );

    let announced = driver.announce().expect_err("a refusal");
    let served = driver.serve().await.expect_err("a refusal");

    assert_eq!(
        announced.to_string(),
        "using the tui driver: it is not bound yet"
    );
    assert_eq!(
        served.to_string(),
        "using the tui driver: it is not bound yet"
    );
}

#[tokio::test]
async fn a_panic_inside_the_loop_still_leaves_the_screen_and_comes_back_as_a_join_error() {
    let (screen, recording) = recording_screen();

    let mut keyboard = MockKeyboard::new();
    keyboard
        .expect_read()
        .returning(|_| panic!("the keyboard exploded"));

    let error = play(screen, keyboard).await.expect_err("a join error");

    assert!(matches!(error, TuiDriverError::Join { .. }));
    assert_eq!(*recording.left.lock().expect("the leave count"), 1);
}

#[tokio::test]
async fn a_driver_bound_and_dropped_without_serve_restores_the_terminal() {
    let (screen, recording) = recording_screen();
    let mut driver = driver(TuiDriverConfig::default(), screen, MockKeyboard::new());
    driver.bind().await.expect("a bound driver");

    drop(driver);

    assert_eq!(*recording.left.lock().expect("the leave count"), 1);
}

#[tokio::test]
async fn a_tick_of_zero_is_refused_at_bind_naming_the_key() {
    let mut screen = MockScreen::new();
    screen.expect_enter().never();

    let mut driver = driver(TuiDriverConfig { tick_ms: 0 }, screen, MockKeyboard::new());

    let error = driver.bind().await.expect_err("a refusal");

    assert_eq!(
        error.to_string(),
        "reading tick_ms for the tui driver: 0 is below 1 ms"
    );
}
