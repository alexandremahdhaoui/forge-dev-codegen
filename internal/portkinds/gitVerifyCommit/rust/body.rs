{{- define "system" -}}
{{ .Header }}

use std::path::Path;

use {{ .CratePath }}adapter::run_git::Git;
use {{ .CratePath }}adapter::run_git_signatures::{
    path_of_the_signers, repository_of_the_signers, signer_of, unsigned_commit, Place, DATE_AND_KEY,
};
use {{ .CratePath }}adapter::run_names::path_below;
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{GitVerifyCommit, Verified};

pub fn read(directory: &Path, program: &Path, signers_directory: &Path, request: &GitVerifyCommit) -> Result<Verified, Cause> {
    let programs = &Programs::default();
    let repository = path_below(directory, &request.path)?;
    let git = Git::new(programs, program, &repository)?;
    let signers = &path_of_the_signers(signers_directory, &request.allowed_signers)?;
    if let Some(Place { repository, link }) = repository_of_the_signers(directory, &repository, signers)? {
        return Ok(Verified::SignersInRepository { repository, link });
    }
    git.refuse_an_open_merge()?;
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
