use super::page::page;
use super::NotebookMemory;
use crate::port::failure::Cause;

pub fn title(adapter: &NotebookMemory) -> Result<String, Cause> {
    Ok(page(adapter)?.title.clone())
}
