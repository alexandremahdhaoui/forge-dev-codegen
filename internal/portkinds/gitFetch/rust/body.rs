{{- define "system" -}}
{{ .Header }}

use std::path::Path;

use {{ .CratePath }}adapter::run_git::{fetched_reference, refuse_a_bad_address, Git};
use {{ .CratePath }}adapter::run_names::{path_below, quoted, quoted_path};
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
    let own = git.commits_without("HEAD", newest.as_deref())?;
    let mut states = Vec::from_iter(git.known_commit(address, branch)?);
    if newest.is_some() {
        states.extend(git.commits_of_the_remotes(address, branch)?);
    }
    for state in states {
        let lost = git.commits_without(&state, newest.as_deref())?;
        if own.iter().any(|commit| lost.contains(commit)) {
            git.remember(&state, address, branch)?;
            let is_gone = newest.is_none();
            return Ok(Fetched::Rewritten { is_gone });
        }
    }
    if let Some(signers) = &request.allowed_signers {
        let here = format!("the checked out branch in {}", quoted_path(&repository));
        refuse_a_commit_without_a_known_signature(&git, &own, &here, signers)?;
        if let Some(commit) = &newest {
            let new = git.commits_without(commit, Some("HEAD"))?;
            let there = format!("{} at {}", quoted(branch), quoted(address));
            refuse_a_commit_without_a_known_signature(&git, &new, &there, signers)?;
        }
    }
    let Some(commit) = newest else {
        return Ok(Fetched::Empty);
    };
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

fn refuse_a_commit_without_a_known_signature(git: &Git, commits: &[String], place: &str, signers: &str) -> Result<(), Cause> {
    let setting = format!("gpg.ssh.allowedSignersFile={signers}");
    let mut arguments = REFUSE_OTHER_FORMATS.to_vec();
    arguments.extend(["-c", &setting, "verify-commit"]);
    for commit in commits {
        if let Err(failed) = git.bytes(&[&arguments[..], &[commit.as_str()]].concat()) {
            let reason = another_format(git, commit)?.unwrap_or(failed);
            return Err(reason.during(format!("no allowed key signed the commit {commit} of {place}")));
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
