use super::page::page;
use super::NotebookMemory;
use crate::port::failure::Cause;

pub fn words(adapter: &NotebookMemory) -> Result<Vec<String>, Cause> {
    Ok(page(adapter)?.words.clone())
}
