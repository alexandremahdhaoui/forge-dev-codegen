use crate::controller::{ControllerError, NotebookController, NotebookControllerImpl};
use crate::types::typed::Typed;
use crate::types::words::Words;

impl NotebookController for NotebookControllerImpl {
    fn sort(&self, input: Words) -> Result<Typed, ControllerError> {
        self.notebook.keep(&input.text, Some("a note".to_string()), &input.words, b"raw", true, u64::MAX)?;
        self.notebook.resize(7)?;

        let mut words = self.notebook.words()?;
        words.sort();

        let text = format!(
            "{} {} {:?} {:?} {} {} {}",
            self.notebook.title()?,
            words.join(" "),
            self.notebook.note()?,
            self.notebook.raw()?,
            self.notebook.is_pinned()?,
            self.notebook.size()?,
            self.notebook.stamp()?,
        );

        Ok(Typed { text })
    }
}
