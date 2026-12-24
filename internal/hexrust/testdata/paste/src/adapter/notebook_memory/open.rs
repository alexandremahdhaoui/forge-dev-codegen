use std::sync::Mutex;

use super::page::Page;
use super::{NotebookMemory, NotebookMemoryConfig};
use crate::port::failure::Cause;

pub fn open(config: NotebookMemoryConfig) -> Result<NotebookMemory, Cause> {
    let word_limit = usize::try_from(config.word_limit)
        .map_err(|error| Cause::of("reading the word limit", error))?;

    Ok(NotebookMemory {
        pen: config.pen,
        word_limit,
        page: Mutex::new(Page::default()),
    })
}
