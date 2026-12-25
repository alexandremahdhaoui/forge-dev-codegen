use crate::controller::{ControllerError, GreetingController, GreetingControllerImpl};
use crate::types::answer::Answer;
use crate::types::guest::Guest;
use crate::types::invitation::Invitation;
use crate::types::neighborhood::Neighborhood;
use crate::types::volume::Volume;

impl GreetingController for GreetingControllerImpl {
    fn close(&self, input: Volume) -> Result<(), ControllerError> {
        if input.loud {
            return Err(ControllerError::room_is_closed());
        }

        Ok(())
    }

    fn greet(&self, input: Guest) -> Result<Answer, ControllerError> {
        if input.name.is_empty() {
            return Err(ControllerError::guest_has_no_name(&input.token));
        }

        Ok(Answer {
            text: format!(
                "{} {:?}\n{}\n{}\n{:?}\n",
                input.token,
                input.token,
                input.codes.join(" "),
                input.pin,
                input.labels
            ),
        })
    }

    fn invite(&self, input: Invitation) -> Result<Answer, ControllerError> {
        let text = format!("{} seats for {} and {:?}\n", input.pin, input.name, input.guests);

        Ok(Answer {
            text: if input.loud { text.to_uppercase() } else { text },
        })
    }

    fn neighbors(&self, input: Neighborhood) -> Result<Answer, ControllerError> {
        let lines = input.neighbors.iter().map(|neighbor| format!("{} lives at {}\n", neighbor.name, neighbor.door));

        Ok(Answer { text: lines.collect() })
    }

    fn ping(&self, input: Volume) -> Result<Answer, ControllerError> {
        Ok(Answer {
            text: if input.loud { "PONG" } else { "pong" }.to_string(),
        })
    }
}
