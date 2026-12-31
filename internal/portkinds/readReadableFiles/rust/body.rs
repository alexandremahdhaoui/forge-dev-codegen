{{- define "system" -}}
{{ .Header }}

use std::path::Path;

use {{ .CratePath }}adapter::run_listing::files_below;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{ReadReadableFiles, ReadableFiles, UnreadableFile};

pub fn read(directory: &Path, request: &ReadReadableFiles) -> Result<Option<ReadableFiles>, Cause> {
    let listing = files_below(directory, &request.path)?;
    Ok(listing.map(|listing| ReadableFiles {
        files: listing.files,
        unreadable: listing.failures.into_iter().map(|(path, cause)| unreadable(&path, &cause)).collect(),
    }))
}

fn unreadable(path: &Path, cause: &Cause) -> UnreadableFile {
    let path = match path.to_str() {
        Some("") => ".".to_string(),
        Some(path) => path.to_string(),
        None => path.as_os_str().to_string_lossy().into_owned(),
    };
    UnreadableFile { path, reason: cause.chain() }
}
{{ end -}}
