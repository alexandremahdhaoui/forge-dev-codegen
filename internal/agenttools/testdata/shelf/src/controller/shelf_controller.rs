use std::collections::BTreeMap;

use crate::controller::{ControllerError, ShelfControllerImpl, ShelfMethods, ShelfReadOnlyPorts};
use crate::types::book::Book;
use crate::types::books_messages::GetBookRequest;
use crate::types::mood::Mood;
use crate::types::place::Place;
use crate::types::title::Title;

impl ShelfMethods for ShelfControllerImpl {
    fn divide(&self, _: &ShelfReadOnlyPorts) -> Result<Book, ControllerError> {
        Ok(book_for(f64::NAN))
    }

    fn look_up(&self, ports: &ShelfReadOnlyPorts, input: Title) -> Result<Book, ControllerError> {
        let found = ports.books_client.get_book(GetBookRequest { title: input.title })?;

        Ok(book_for(found.price))
    }

    fn panic(&self, _: &ShelfReadOnlyPorts) -> Result<(), ControllerError> {
        panic!("the test wants this panic")
    }

    fn rest(&self, _: &ShelfReadOnlyPorts) -> Result<(), ControllerError> {
        Ok(())
    }
}

fn book_for(price: f64) -> Book {
    Book {
        authors: vec!["Ada".to_string(), "Linus".to_string()],
        is_lent: false,
        moods: vec![vec![Mood::Calm, Mood::VeryLoud], Vec::new()],
        note: None,
        price,
        shelves: BTreeMap::from([("left".to_string(), Some(Place { row: 9_007_199_254_740_993 })), ("right".to_string(), None)]),
    }
}
