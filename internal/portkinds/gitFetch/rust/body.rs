{{- define "system" -}}
{{ .Header }}

use std::path::Path;

use {{ .CratePath }}adapter::run_git::{refuse_an_option, Git};
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::GitFetch;

pub fn read(program: &Path, repository: &Path, request: &GitFetch) -> Result<String, Cause> {
    let programs = &Programs::default();
    let git = Git {
        programs,
        program,
        repository,
    };
    refuse_an_option(&request.remote)?;
    let fetched = format!("refs/remotes/{}/{}", request.remote, request.branch);
    let update = format!("+refs/heads/{}:{fetched}", request.branch);
    git.in_the_terminal(&["fetch", "--quiet", &request.remote, &update])?;
    if let Some(signers) = &request.allowed_signers {
        refuse_a_commit_without_a_known_signature(&git, &fetched, signers)?;
    }
    git.commit(&fetched)
}

fn refuse_a_commit_without_a_known_signature(git: &Git, fetched: &str, signers: &str) -> Result<(), Cause> {
    let setting = format!("gpg.ssh.allowedSignersFile={signers}");
    let commits = git.text(&["rev-list", fetched, "--not", "HEAD"])?;
    for commit in commits.lines() {
        git.bytes(&["-c", &setting, "verify-commit", commit])
            .map_err(|_| Cause::new(format!("no allowed key signed the commit {commit} of {fetched}")))?;
    }
    Ok(())
}
{{ end -}}
