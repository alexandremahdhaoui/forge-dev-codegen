{{- define "system" -}}
{{ .Header }}

use std::path::Path;

use {{ .CratePath }}adapter::run_git::Git;
use {{ .CratePath }}adapter::run_git_signatures::{signer_of, unsigned_commit, DATE_AND_KEY};
use {{ .CratePath }}adapter::run_names::path_below;
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{GitVerifyCommit, Verified};

pub fn read(directory: &Path, program: &Path, request: &GitVerifyCommit) -> Result<Verified, Cause> {
    let programs = &Programs::default();
    let repository = path_below(directory, &request.path)?;
    let git = Git::new(programs, program, &repository)?;
    let signers = &request.allowed_signers;
    let Some(commit) = git.commit_at("HEAD")? else {
        return Ok(Verified::NoCommit);
    };
    if let Some(unsigned) = unsigned_commit(&git, &commit, true, signers)? {
        return Ok(Verified::NotSigned(unsigned));
    }
    let signer = signer_of(&git, &commit, DATE_AND_KEY, signers)?;
    let key = signer.key.ok_or_else(|| Cause::new(format!("git names no key for the commit {commit}")))?;
    Ok(Verified::Signed {
        commit,
        date: signer.date,
        key,
    })
}
{{ end -}}
