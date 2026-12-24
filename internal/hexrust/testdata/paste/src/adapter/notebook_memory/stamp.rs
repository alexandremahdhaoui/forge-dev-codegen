use super::page::page;
use super::NotebookMemory;
use crate::port::failure::Cause;

pub fn stamp(adapter: &NotebookMemory) -> Result<u64, Cause> {
    Ok(page(adapter)?.stamp)
}
