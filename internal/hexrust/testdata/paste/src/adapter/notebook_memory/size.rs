use super::page::page;
use super::NotebookMemory;
use crate::port::failure::Cause;

pub fn size(adapter: &NotebookMemory) -> Result<u32, Cause> {
    Ok(page(adapter)?.size)
}
