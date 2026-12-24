use super::page::page;
use super::NotebookMemory;
use crate::port::failure::Cause;

pub fn note(adapter: &NotebookMemory) -> Result<Option<String>, Cause> {
    Ok(page(adapter)?.note.clone())
}
