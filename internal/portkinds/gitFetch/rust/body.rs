{{- define "system" -}}
{{ .Header }}

use std::path::Path;

use {{ .CratePath }}adapter::run_git::{fetched_reference, refuse_a_bad_address, Git};
use {{ .CratePath }}adapter::run_names::{path_below, quoted};
use {{ .CratePath }}adapter::run_programs::{self, Programs};
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{Fetched, GitFetch};

const NO_SUCH_BRANCH: i32 = 2;
const ALLOWED_FORMAT: &str = "SSH SIGNATURE";
const REFUSE_OTHER_FORMATS: [&str; 6] = [
    "-c",
    "gpg.program=false",
    "-c",
    "gpg.openpgp.program=false",
    "-c",
    "gpg.x509.program=false",
];

enum Remote {
    Newest(String),
    WithoutTheBranch,
    Unreachable { reason: String },
}

pub fn read(directory: &Path, program: &Path, request: &GitFetch) -> Result<Fetched, Cause> {
    let programs = &Programs::default();
    let repository = path_below(directory, &request.path)?;
    let git = Git::new(programs, program, &repository)?;
    let (address, branch) = (&request.address, &request.branch);
    refuse_a_bad_address(address, &repository)?;
    let newest = match fetch(&git, address, branch)? {
        Remote::Newest(commit) => Some(commit),
        Remote::WithoutTheBranch => None,
        Remote::Unreachable { reason } => return Ok(Fetched::Unreachable { reason }),
    };
    if let Some(known) = git.known_commit(address, branch)? {
        if is_rewritten(&git, &known, newest.as_deref())? {
            return Ok(Fetched::Rewritten);
        }
    }
    let Some(commit) = newest else {
        return Ok(Fetched::Empty);
    };
    if let Some(signers) = &request.allowed_signers {
        refuse_a_commit_without_a_known_signature(&git, &commit, request, signers)?;
    }
    git.remember(&commit, address, branch)?;
    Ok(Fetched::Fetched { commit })
}

fn fetch(git: &Git, address: &str, branch: &str) -> Result<Remote, Cause> {
    let reference = git.branch(branch)?;
    let fetched = fetched_reference(address, branch);
    let update = format!("+{reference}:{fetched}");
    let Err(failed) = git.in_the_terminal(&["fetch", "--quiet", "--no-tags", "--no-write-fetch-head", address, &update]) else {
        return git.commit(&fetched).map(Remote::Newest);
    };
    let arguments = ["ls-remote", "--exit-code", "--heads", address, &reference];
    let output = run_programs::finish(git.command(&arguments)?).map_err(|source| git.failed(&arguments, source))?;
    match output.status.code() {
        None | Some(0) => Err(failed),
        Some(NO_SUCH_BRANCH) => Ok(Remote::WithoutTheBranch),
        Some(_) => Ok(Remote::Unreachable {
            reason: String::from_utf8_lossy(&output.stderr).trim().to_string(),
        }),
    }
}

fn is_rewritten(git: &Git, known: &str, newest: Option<&str>) -> Result<bool, Cause> {
    for shared in git.shared_commits("HEAD", known)? {
        let is_kept = match newest {
            Some(newest) => git.holds(&shared, newest)?,
            None => false,
        };
        if !is_kept {
            return Ok(true);
        }
    }
    Ok(false)
}

fn refuse_a_commit_without_a_known_signature(git: &Git, newest: &str, request: &GitFetch, signers: &str) -> Result<(), Cause> {
    let setting = format!("gpg.ssh.allowedSignersFile={signers}");
    let mut arguments = REFUSE_OTHER_FORMATS.to_vec();
    arguments.extend(["-c", &setting, "verify-commit"]);
    let commits = git.text(&["rev-list", newest, "--not", "HEAD"])?;
    for commit in commits.lines() {
        if let Err(failed) = git.bytes(&[&arguments[..], &[commit]].concat()) {
            let reason = another_format(git, commit)?.unwrap_or(failed);
            let (branch, address) = (quoted(&request.branch), quoted(&request.address));
            return Err(reason.during(format!("no allowed key signed the commit {commit} of {branch} at {address}")));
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
