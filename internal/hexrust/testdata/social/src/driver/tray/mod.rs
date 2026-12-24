use std::sync::Arc;

use crate::controller::changes::ChangesController;
use crate::types::note::Note;

pub struct TrayDriver {
    pub note_changes: Arc<dyn ChangesController<Note>>,
}
