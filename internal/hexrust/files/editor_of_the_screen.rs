use std::path::PathBuf;
use std::process::Command;

use crate::adapter::run_names::{path_below, quoted_path};
use crate::port::failure::Cause;

const START_THE_EDITOR: &str = r#"eval "${VISUAL:-${EDITOR:-vi}} \"\$1\"""#;

pub struct EditorOfTheScreen {
    directories: Vec<(&'static str, PathBuf)>,
}

impl EditorOfTheScreen {
    pub fn new(directories: Vec<(&'static str, PathBuf)>) -> Self {
        Self { directories }
    }

    pub fn open(&self, directory: &str, path: &str) -> Result<(), String> {
        self.edit(directory, path).map_err(|cause| cause.chain())
    }

    fn edit(&self, directory: &str, path: &str) -> Result<(), Cause> {
        let known = self.directories.iter().find(|(name, _)| *name == directory);
        let (_, root) = known.ok_or_else(|| Cause::new(format!("the screen knows no directory {directory}")))?;
        let file = path_below(root, path)?;

        std::fs::read(&file).map_err(|error| Cause::of(format!("reading {}", quoted_path(&file)), error))?;

        let status = Command::new("/bin/sh")
            .args(["-c", START_THE_EDITOR, "sh"])
            .arg(&file)
            .status()
            .map_err(|error| Cause::of("starting the editor", error))?;

        match status.success() {
            true => Ok(()),
            false => Err(Cause::new(format!("the editor ended with {status}, set VISUAL or EDITOR to choose another editor"))),
        }
    }
}
