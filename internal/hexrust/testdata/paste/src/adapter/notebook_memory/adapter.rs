use std::path::PathBuf;
use std::sync::Mutex;

use super::page::Page;

pub struct NotebookMemory {
    pub(super) pen: PathBuf,
    pub(super) word_limit: usize,
    pub(super) page: Mutex<Page>,
}
