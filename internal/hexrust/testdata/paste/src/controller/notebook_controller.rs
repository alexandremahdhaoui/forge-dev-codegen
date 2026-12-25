use std::collections::BTreeMap;

use crate::controller::{ControllerError, NotebookController, NotebookControllerImpl};
use crate::types::mood::Mood;
use crate::types::place::Place;
use crate::types::typed::Typed;
use crate::types::words::Words;

impl NotebookController for NotebookControllerImpl {
    fn sort(&self, input: Words) -> Result<Typed, ControllerError> {
        let place = Place { path: "here".to_string() };
        let labels = BTreeMap::from([("colour".to_string(), "red".to_string())]);

        self.notebook.keep(&input.text, Some("a note".to_string()), &input.words, b"raw", true, i64::MAX)?;
        self.notebook.mark(&place, std::slice::from_ref(&place), &labels, Mood::Calm, 0.5)?;

        let mut words = self.notebook.words()?;
        words.sort();

        let text = format!(
            "{} {} {:?} {:?} {} {} {} {:?} {:?} {}",
            self.notebook.title()?,
            words.join(" "),
            self.notebook.note()?,
            self.notebook.raw()?,
            self.notebook.is_pinned()?,
            self.notebook.stamp()?,
            self.notebook.places()?.len(),
            self.notebook.labels()?,
            self.notebook.mood()?,
            self.notebook.weight()?,
        );

        Ok(Typed { text })
    }
}
