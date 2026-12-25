use std::sync::mpsc::{channel, Receiver};

use crate::controller::{ControllerError, GameController, GameControllerImpl};
use crate::types::count::Count;
use crate::types::listener::Listener;
use crate::types::measures::Measures;
use crate::types::step::Step;

impl GameController for GameControllerImpl {
    fn count(&self, _input: Listener) -> Result<Receiver<Count>, ControllerError> {
        let (_, counts) = channel();

        Ok(counts)
    }

    fn end(&self, _input: Listener) -> Result<(), ControllerError> {
        Ok(())
    }

    fn leave(&self) -> Result<(), ControllerError> {
        Ok(())
    }

    fn measure(&self, input: Measures) -> Result<Measures, ControllerError> {
        Ok(input)
    }

    fn r#move(&self, input: Step) -> Result<(), ControllerError> {
        Err(ControllerError::place_is_closed(input.place.name))
    }
}
