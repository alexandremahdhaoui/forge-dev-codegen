use std::collections::BTreeMap;

use crate::controller::{ControllerError, StaffControllerImpl, StaffMethods};
use crate::types::guest::Guest;
use crate::types::question::Question;
use crate::types::room::Room;
use crate::types::room_kind::RoomKind;
use crate::types::stay::Stay;
use crate::types::stay_state::StayState;

impl StaffMethods for StaffControllerImpl {
    fn find_stay(&self, input: Question) -> Result<Stay, ControllerError> {
        let wishes = input.texts.into_iter().enumerate();

        Ok(Stay {
            wishes: wishes.map(|(i, text)| (text, i.to_string())).collect(),
            ..empty(StayState::Booked)
        })
    }

    fn list_rooms(&self, input: Question) -> Result<Vec<Room>, ControllerError> {
        let room = |(i, number): (usize, String)| Room {
            kind: RoomKind::Double,
            floor: i64::try_from(i).unwrap_or_default(),
            price_per_night: number.parse().unwrap_or(-1),
            tidy: i % 2 == 0,
            temperature: number.parse().ok(),
            number,
        };

        Ok(input.texts.into_iter().enumerate().map(room).collect())
    }

    fn list_stays(&self, input: Question) -> Result<Vec<Stay>, ControllerError> {
        let texts = input.texts.iter().enumerate();

        Ok(texts.map(|(i, text)| stay(text, i % 2 == 0)).collect())
    }
}

fn empty(state: StayState) -> Stay {
    Stay {
        id: String::new(),
        room: String::new(),
        guest: guest("", ""),
        companions: Vec::new(),
        wishes: BTreeMap::new(),
        wishes_of_each_day: Vec::new(),
        seats: Vec::new(),
        notes: Vec::new(),
        last_day: String::new(),
        state,
        wake_up_at: None,
    }
}

fn guest(id: &str, name: &str) -> Guest {
    Guest {
        id: id.to_string(),
        name: name.to_string(),
    }
}

fn stay(text: &str, is_complete: bool) -> Stay {
    let own = text.to_string();
    let pair = |name: &str, wish: &str| (name.to_string(), wish.to_string());

    let known = Stay {
        id: own.clone(),
        room: "12".to_string(),
        guest: guest("", text),
        wishes: BTreeMap::from([pair("pillow", "soft"), pair(text, text)]),
        last_day: "2026-12-27".to_string(),
        ..empty(StayState::InHouse)
    };

    if !is_complete {
        return known;
    }

    Stay {
        wake_up_at: Some(own.clone()),
        companions: vec![guest(text, "ada"), guest("", text)],
        wishes_of_each_day: vec![BTreeMap::from([pair(text, text), pair("a", text)]), BTreeMap::new()],
        seats: vec![vec![own.clone(), "b".to_string()], Vec::new(), vec![own.clone()]],
        notes: vec![Some(own), None],
        ..known
    }
}
