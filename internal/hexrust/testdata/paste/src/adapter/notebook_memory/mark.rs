use std::collections::BTreeMap;

use super::page::page;
use super::NotebookMemory;
use crate::port::failure::Cause;
use crate::types::mood::Mood;
use crate::types::place::Place;

pub fn mark(
    adapter: &NotebookMemory,
    place: &Place,
    others: &[Place],
    labels: &BTreeMap<String, String>,
    mood: Mood,
    weight: f64,
) -> Result<(), Cause> {
    let mut page = page(adapter)?;
    page.places = [std::slice::from_ref(place), others].concat();
    page.labels = labels.clone();
    page.mood = Some(mood);
    page.weight = weight;

    Ok(())
}
