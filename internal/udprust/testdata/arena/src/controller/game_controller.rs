use crate::controller::{ControllerError, GameControllerImpl, GameMethods};
use crate::types::count::Count;
use crate::types::event_stream::Events;
use crate::types::listener::Listener;
use crate::types::measures::Measures;
use crate::types::step::Step;

impl GameMethods for GameControllerImpl {
    fn count(&self, _input: Listener) -> Result<Events<Count>, ControllerError> {
        let (_, counts) = Events::channel();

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
