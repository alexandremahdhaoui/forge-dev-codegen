use std::collections::BTreeMap;

use crate::controller::{ControllerError, PartyControllerImpl, PartyMethods};
use crate::types::badge::Badge;
use crate::types::card::Card;
use crate::types::choice::Choice;
use crate::types::crowd::Crowd;
use crate::types::drink::Drink;
use crate::types::guest::Guest;
use crate::types::letter::Letter;
use crate::types::letter_choice::LetterChoice;
use crate::types::mood::Mood;
use crate::types::person::Person;
use crate::types::seat::Seat;
use crate::types::seat_choice::SeatChoice;
use crate::types::wanted::Wanted;

impl PartyMethods for PartyControllerImpl {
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

    fn cards(&self, input: Wanted) -> Result<Vec<Card>, ControllerError> {
        let is_wanted = |name: &&str| input.card_names.is_empty() || input.card_names.iter().any(|other| other == name);
        let card = |name: &str| Card {
            person: Person {
                name: name.to_string(),
            },
        };

        Ok(["ada", "bob", "bob", "eve"].into_iter().filter(is_wanted).map(card).collect())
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

    fn read(&self, input: LetterChoice) -> Result<Person, ControllerError> {
        let Letter { content, path } = input.letter;

        Ok(Person {
            name: format!("{path} holds {} bytes: {}", content.len(), String::from_utf8_lossy(&content)),
        })
    }

    fn seats(&self, input: SeatChoice) -> Result<Vec<Guest>, ControllerError> {
        self.list(Choice { crowd: input.crowd })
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
