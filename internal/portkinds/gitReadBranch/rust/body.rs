{{- define "system" -}}
{{ .Header }}

use std::path::Path;

use {{ .CratePath }}adapter::run_git::Git;
use {{ .CratePath }}adapter::run_names::path_below;
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::GitReadBranch;

pub fn read(directory: &Path, program: &Path, request: &GitReadBranch) -> Result<String, Cause> {
    let programs = &Programs::default();
    let repository = path_below(directory, &request.path)?;
    Git::new(programs, program, &repository)?.checked_out_branch()
}
{{ end -}}
