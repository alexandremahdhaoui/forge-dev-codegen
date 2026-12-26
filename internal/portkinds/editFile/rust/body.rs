{{- define "system" -}}
{{ .Header }}

use std::ffi::OsStr;
use std::path::Path;
use std::process::Stdio;

use {{ .CratePath }}adapter::run_files::Place;
use {{ .CratePath }}adapter::run_names::quoted_path;
use {{ .CratePath }}adapter::run_programs::{refuse_a_missing_program, Programs};
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::EditFile;

const START_THE_EDITOR: &str = r#"eval "${VISUAL:-${EDITOR:-vi}} \"\$1\"""#;

pub fn read(directory: &Path, shell: &Path, request: &EditFile) -> Result<Vec<u8>, Cause> {
    let path = Place::new(directory, &request.path)?.path();
    content_of(&path)?;
    refuse_a_missing_program(shell, None)?;
    let arguments = [OsStr::new("-c"), OsStr::new(START_THE_EDITOR), OsStr::new("sh"), path.as_os_str()];
    let status = Programs::default()
        .command(shell, &arguments)?
        .stdin(Stdio::inherit())
        .status()
        .map_err(|error| Cause::of("starting the editor", error))?;
    if !status.success() {
        return Err(Cause::new(format!("the editor ended with {status}, set VISUAL or EDITOR to choose another editor")));
    }
    content_of(&path)
}

fn content_of(path: &Path) -> Result<Vec<u8>, Cause> {
    std::fs::read(path).map_err(|error| Cause::of(format!("reading {}", quoted_path(path)), error))
}
{{ end -}}
