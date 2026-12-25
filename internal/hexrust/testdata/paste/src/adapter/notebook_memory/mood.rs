use super::page::page;
use super::NotebookMemory;
use crate::port::failure::Cause;
use crate::types::mood::Mood;

pub fn mood(adapter: &NotebookMemory) -> Result<Option<Mood>, Cause> {
    Ok(page(adapter)?.mood)
}
