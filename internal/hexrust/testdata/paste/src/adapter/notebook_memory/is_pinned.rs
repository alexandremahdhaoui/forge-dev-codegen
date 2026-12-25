use super::page::page;
use super::NotebookMemory;
use crate::port::failure::Cause;

pub fn is_pinned(adapter: &NotebookMemory) -> Result<bool, Cause> {
    Ok(page(adapter)?.is_pinned)
}
