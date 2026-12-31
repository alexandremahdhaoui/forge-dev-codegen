{{- define "system" -}}
{{ .Header }}

use std::io::ErrorKind;
use std::path::Path;

use {{ .CratePath }}adapter::run_names::{quoted_path, refuse_a_relative_path};
use {{ .CratePath }}port::failure::Cause;

pub fn read(directory: &Path) -> Result<Option<Vec<String>>, Cause> {
    refuse_a_relative_path(directory)?;
    let failed = |error| Cause::of(format!("listing the directory {}", quoted_path(directory)), error);
    let entries = match directory.read_dir() {
        Ok(entries) => entries,
        Err(error) if error.kind() == ErrorKind::NotFound => return Ok(None),
        Err(error) => return Err(failed(error)),
    };
    let mut names = Vec::new();
    for entry in entries {
        let entry = entry.map_err(failed)?;
        if entry.path().is_dir() {
            names.push(entry.file_name().into_string().map_err(|_| {
                let place = quoted_path(&entry.path());
                Cause::new(format!("the name of {place} is not written in UTF-8, rename the directory and start the command again"))
            })?);
        }
    }
    names.sort();
    Ok(Some(names))
}
{{ end -}}
