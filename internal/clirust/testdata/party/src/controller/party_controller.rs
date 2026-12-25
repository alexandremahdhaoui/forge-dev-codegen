use std::collections::BTreeMap;

use crate::controller::{ControllerError, PartyController, PartyControllerImpl};
use crate::types::badge::Badge;
use crate::types::choice::Choice;
use crate::types::crowd::Crowd;
use crate::types::drink::Drink;
use crate::types::guest::Guest;
use crate::types::mood::Mood;
use crate::types::seat::Seat;

impl PartyController for PartyControllerImpl {
    fn badge(&self, input: Badge) -> Result<Guest, ControllerError> {
        Ok(Guest {
            drinks: vec![Drink {
                title: input.password.clone(),
            }],
            marks: BTreeMap::from([(input.password.clone(), 1)]),
            name: input.password.clone(),
            note: Some(format!("the password is {}.\u{9b}\u{202e}", input.password)),
            visits: input.password.parse().unwrap_or_default(),
            ..ada()
        })
    }

    fn host(&self) -> Result<Guest, ControllerError> {
        Ok(ada())
    }

    fn list(&self, input: Choice) -> Result<Vec<Guest>, ControllerError> {
        Ok(match input.crowd {
            Crowd::None => Vec::new(),
            Crowd::Some => vec![ada(), bob()],
            Crowd::Endless => vec![Guest {
                weight: f64::INFINITY,
                ..bob()
            }],
        })
    }
}

fn ada() -> Guest {
    Guest {
        drinks: vec![Drink {
            title: "tea & 🍋".to_string(),
        }],
        is_new: true,
        marks: BTreeMap::from([("8080".to_string(), 1)]),
        mood: Mood::VeryLoud,
        name: "ada".to_string(),
        note: Some("a: b\nc".to_string()),
        seat: Some(Seat { row: 2, side: None }),
        visits: 12,
        weight: 1.5,
    }
}

fn bob() -> Guest {
    Guest {
        drinks: Vec::new(),
        is_new: false,
        marks: BTreeMap::new(),
        mood: Mood::Calm,
        name: "8080".to_string(),
        note: None,
        seat: None,
        visits: -1,
        weight: 2.0,
    }
}
