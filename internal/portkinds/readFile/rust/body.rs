{{- define "system" -}}
{{ .Header }}

use std::path::Path;

use {{ .CratePath }}adapter::run_files::{self, Found, Place};
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{FileContent, ReadFile};

pub fn read(directory: &Path, request: &ReadFile) -> Result<Option<FileContent>, Cause> {
    let place = Place::new(directory, &request.path)?;
    match run_files::look(&place)? {
        Found::Nothing => Ok(None),
        Found::File { mode, content, .. } => Ok(Some(FileContent { mode, content })),
        Found::Other { .. } => Err(Cause::new(format!("{place} is not a regular file"))),
    }
}
{{ end -}}
