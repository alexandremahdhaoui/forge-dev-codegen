use std::collections::BTreeMap;

use crate::controller::{ControllerError, NotebookControllerImpl, NotebookMethods, NotebookPorts};
use crate::types::mood::Mood;
use crate::types::place::Place;
use crate::types::typed::Typed;
use crate::types::words::Words;

impl NotebookMethods for NotebookControllerImpl {
    fn sort(&self, ports: &NotebookPorts, input: Words) -> Result<Typed, ControllerError> {
        let place = Place { path: "here".to_string() };
        let labels = BTreeMap::from([("colour".to_string(), "red".to_string())]);

        ports.notebook.keep(&input.text, Some("a note".to_string()), &input.words, b"raw", true, i64::MAX)?;
        ports.notebook.mark(&place, std::slice::from_ref(&place), &labels, Mood::Calm, 0.5)?;

        let mut words = ports.notebook.words()?;
        words.sort();

        let text = format!(
            "{} {} {:?} {:?} {} {} {} {:?} {:?} {}",
            ports.notebook.title()?,
            words.join(" "),
            ports.notebook.note()?,
            ports.notebook.raw()?,
            ports.notebook.is_pinned()?,
            ports.notebook.stamp()?,
            ports.notebook.places()?.len(),
            ports.notebook.labels()?,
            ports.notebook.mood()?,
            ports.notebook.weight()?,
        );

        Ok(Typed { text })
    }
}
