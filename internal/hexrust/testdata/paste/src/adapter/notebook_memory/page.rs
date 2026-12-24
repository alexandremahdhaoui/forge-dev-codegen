use std::collections::BTreeMap;
use std::sync::MutexGuard;

use super::NotebookMemory;
use crate::port::failure::Cause;
use crate::types::mood::Mood;
use crate::types::place::Place;

#[derive(Default)]
pub struct Page {
    pub title: String,
    pub note: Option<String>,
    pub words: Vec<String>,
    pub raw: Vec<u8>,
    pub is_pinned: bool,
    pub stamp: i64,
    pub places: Vec<Place>,
    pub labels: BTreeMap<String, String>,
    pub mood: Option<Mood>,
    pub weight: f64,
}

pub fn page(adapter: &NotebookMemory) -> Result<MutexGuard<'_, Page>, Cause> {
    adapter
        .page
        .lock()
        .map_err(|error| Cause::of("locking the page", error))
}
