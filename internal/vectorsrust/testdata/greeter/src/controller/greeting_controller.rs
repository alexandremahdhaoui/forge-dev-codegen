use crate::controller::{ControllerError, GreetingControllerImpl, GreetingMethods};
use crate::types::count_greeting::CountGreeting;
use crate::types::create_greeting::CreateGreeting;
use crate::types::event_stream::Events;
use crate::types::find_greeting::FindGreeting;
use crate::types::greeting::Greeting;
use crate::types::greeting_event::GreetingEvent;
use crate::types::list_greetings::ListGreetings;
use crate::types::subject::Subject;

impl GreetingMethods for GreetingControllerImpl {
    fn count(&self, _subject: Subject, input: CountGreeting) -> Result<Greeting, ControllerError> {
        Err(ControllerError::greeting_is_unknown(input.id))
    }

    fn create(&self, _input: CreateGreeting) -> Result<Greeting, ControllerError> {
        Err(ControllerError::name_is_refused())
    }

    fn remove(&self, _subject: Subject, _input: FindGreeting) -> Result<(), ControllerError> {
        Err(ControllerError::greeting_is_of_another())
    }

    fn list(&self, _input: ListGreetings) -> Result<Vec<Greeting>, ControllerError> {
        Ok(vec![])
    }

    fn watch(&self, _subject: Subject, _input: FindGreeting) -> Result<Events<GreetingEvent>, ControllerError> {
        Err(ControllerError::calls_are_too_many())
    }
}
