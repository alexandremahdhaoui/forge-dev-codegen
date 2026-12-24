use std::sync::MutexGuard;

use super::NotebookMemory;
use crate::port::failure::Cause;

#[derive(Default)]
pub struct Page {
    pub title: String,
    pub note: Option<String>,
    pub words: Vec<String>,
    pub raw: Vec<u8>,
    pub is_pinned: bool,
    pub size: u32,
    pub stamp: u64,
}

pub fn page(adapter: &NotebookMemory) -> Result<MutexGuard<'_, Page>, Cause> {
    adapter
        .page
        .lock()
        .map_err(|error| Cause::of("locking the page", error))
}
