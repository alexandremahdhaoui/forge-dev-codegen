use crate::controller::{ControllerError, ReceptionControllerImpl, ReceptionMethods, ReceptionPorts};
use crate::types::booking::Booking;
use crate::types::names::Names;
use crate::types::outcome::Outcome;
use crate::types::outcomes::Outcomes;
use crate::types::party::Party;
use crate::types::room::Room;
use crate::types::room_state::RoomState;
use crate::types::visit::Visit;

impl ReceptionMethods for ReceptionControllerImpl {
    fn gather(&self, ports: &ReceptionPorts, input: Names) -> Result<Outcomes, ControllerError> {
        let results = ports.meetings.call_in_parallel(visits_of(&input.names));

        Ok(outcomes_of(input.names, results))
    }

    fn simulate(&self, ports: &ReceptionPorts, input: Party) -> Result<Outcomes, ControllerError> {
        let rooms = (1..=input.rooms).map(|number| Room {
            id: number.to_string(),
            guest: String::new(),
            state: RoomState::Free,
        });

        for result in ports.openings.call_in_parallel(rooms.collect()) {
            result?;
        }

        let results = ports.guests.call_in_parallel(visits_of(&input.names));

        Ok(outcomes_of(input.names, results))
    }
}

fn visits_of(names: &[String]) -> Vec<Visit> {
    let party = i64::try_from(names.len()).unwrap_or(i64::MAX);

    names
        .iter()
        .map(|name| Visit {
            guest: name.clone(),
            party,
        })
        .collect()
}

fn outcomes_of<E: Into<ControllerError>>(names: Vec<String>, results: Vec<Result<Booking, E>>) -> Outcomes {
    let outcome = |(guest, result): (String, Result<Booking, E>)| match result {
        Ok(booking) => Outcome {
            guest: booking.guest,
            room: booking.room,
            failure: String::new(),
        },
        Err(error) => Outcome {
            guest,
            room: String::new(),
            failure: error.into().error_type().to_string(),
        },
    };

    Outcomes {
        outcomes: names.into_iter().zip(results).map(outcome).collect(),
    }
}
