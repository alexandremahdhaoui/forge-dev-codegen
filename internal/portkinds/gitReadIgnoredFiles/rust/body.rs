{{- define "system" -}}
{{ .Header }}

use std::path::Path;

use {{ .CratePath }}adapter::run_git::Git;
use {{ .CratePath }}adapter::run_names::{path_below, quoted_path};
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::GitReadIgnoredFiles;

pub fn read(directory: &Path, program: &Path, request: &GitReadIgnoredFiles) -> Result<Option<Vec<String>>, Cause> {
    let programs = &Programs::default();
    let repository = path_below(directory, &request.path)?;
    let place = repository.join(".git");
    let is_a_repository = place
        .try_exists()
        .map_err(|error| Cause::of(format!("inspecting {}", quoted_path(&place)), error))?;

    if !is_a_repository {
        return Ok(None);
    }

    Git::new(programs, program, &repository)?.ignored_files().map(Some)
}
{{ end -}}
