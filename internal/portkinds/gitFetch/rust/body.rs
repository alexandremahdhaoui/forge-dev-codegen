{{- define "system" -}}
{{ .Header }}

use std::path::Path;

use {{ .CratePath }}adapter::run_git::{refuse_an_option, Git};
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::GitFetch;

const ALLOWED_FORMAT: &str = "SSH SIGNATURE";
const REFUSE_OTHER_FORMATS: [&str; 6] = [
    "-c",
    "gpg.program=false",
    "-c",
    "gpg.openpgp.program=false",
    "-c",
    "gpg.x509.program=false",
];

pub fn read(program: &Path, repository: &Path, request: &GitFetch) -> Result<String, Cause> {
    let programs = &Programs::default();
    let git = Git::new(programs, program, repository)?;
    refuse_an_option(&request.remote)?;
    let branch = git.branch(&request.branch)?;
    let fetched = format!("refs/remotes/{}/{}", request.remote, request.branch);
    let update = format!("+{branch}:{fetched}");
    git.in_the_terminal(&["fetch", "--quiet", &request.remote, &update])?;
    let newest = git.commit(&fetched)?;
    if let Some(signers) = &request.allowed_signers {
        refuse_a_commit_without_a_known_signature(&git, &newest, &fetched, signers)?;
    }
    Ok(newest)
}

fn refuse_a_commit_without_a_known_signature(git: &Git, newest: &str, fetched: &str, signers: &str) -> Result<(), Cause> {
    let setting = format!("gpg.ssh.allowedSignersFile={signers}");
    let mut arguments = REFUSE_OTHER_FORMATS.to_vec();
    arguments.extend(["-c", &setting, "verify-commit"]);
    let commits = git.text(&["rev-list", newest, "--not", "HEAD"])?;
    for commit in commits.lines() {
        if let Err(failed) = git.bytes(&[&arguments[..], &[commit]].concat()) {
            let reason = another_format(git, commit)?.unwrap_or(failed);
            return Err(reason.during(format!("no allowed key signed the commit {commit} of {fetched}")));
        }
    }
    Ok(())
}

fn another_format(git: &Git, commit: &str) -> Result<Option<Cause>, Cause> {
    let content = git.bytes(&["cat-file", "commit", commit])?;
    let content = String::from_utf8_lossy(&content);
    let mut headers = content.lines().take_while(|line| !line.is_empty());
    let Some(signature) = headers.find(|line| line.starts_with("gpgsig")) else {
        return Ok(Some(Cause::new("the commit carries no signature")));
    };
    let format = signature.rsplit("-----BEGIN ").next().unwrap_or_default().trim_end_matches('-');
    Ok((format != ALLOWED_FORMAT)
        .then(|| Cause::new(format!("the commit carries a {format}, and only an {ALLOWED_FORMAT} counts"))))
}
{{ end -}}
