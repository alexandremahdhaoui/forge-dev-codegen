{{- define "system" -}}
{{ .Header }}

use std::path::Path;

use {{ .CratePath }}adapter::run_listing::files_below;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{NamedFile, ReadFiles};

pub fn read(directory: &Path, request: &ReadFiles) -> Result<Option<Vec<NamedFile>>, Cause> {
    let Some(listing) = files_below(directory, &request.path)? else {
        return Ok(None);
    };
    match listing.failures.into_iter().next() {
        Some((_, cause)) => Err(cause),
        None => Ok(Some(listing.files)),
    }
}
{{ end -}}
