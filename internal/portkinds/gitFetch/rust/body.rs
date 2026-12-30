{{- define "system" -}}
{{ .Header }}

use std::path::Path;

use {{ .CratePath }}adapter::run_git::{fetched_reference, refuse_a_bad_address, Git, RealAddress};
use {{ .CratePath }}adapter::run_names::{path_below, quoted, quoted_path};
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{Fetched, GitFetch};

const NO_SUCH_BRANCH: i32 = 2;
const ALLOWED_FORMAT: &str = "SSH SIGNATURE";
const NO_SIGNATURE: &str = "the commit carries no signature";
const SIGN_THE_LAST_COMMIT: &str = "sign the commit with git commit --amend --only --allow-empty --no-edit -S";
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
    let reference = git.branch(branch)?;
    let remote = git.real_address(address)?;
    let newest = match fetch(&git, address, &remote, &reference, &fetched_reference(&remote.address, branch))? {
        Remote::Newest(commit) => Some(commit),
        Remote::WithoutTheBranch => None,
        Remote::Unreachable { reason } => return Ok(Fetched::Unreachable { reason }),
    };
    let own = git.commits_without("HEAD", newest.as_deref())?;
    let mut states = Vec::from_iter(git.known_commit(&remote.address, branch)?);
    if newest.is_some() {
        states.extend(git.commits_of_the_remotes(&remote.remotes, branch)?);
    }
    let mut kept = own.clone();
    let mut first_loss = None;
    for state in states {
        let lost = git.commits_without(&state, newest.as_deref())?;
        kept.retain(|commit| !lost.contains(commit));
        if kept.len() < own.len() {
            first_loss.get_or_insert(state);
        }
    }
    if let Some(state) = first_loss {
        git.remember(&state, &remote.address, branch)?;
        return Ok(Fetched::Rewritten {
            is_gone: newest.is_none(),
            own_commits: kept.len(),
        });
    }
    if let Some(signers) = &request.allowed_signers {
        let here = format!("the checked out branch in {}", quoted_path(&repository));
        refuse_a_commit_without_a_known_signature(&git, &own, &here, signers)?;
        if let Some(commit) = &newest {
            let new = git.commits_without(commit, Some("HEAD"))?;
            let there = format!("{} at {}", quoted(branch), quoted(&remote.shown));
            refuse_a_commit_without_a_known_signature(&git, &new, &there, signers)?;
        }
    }
    let Some(commit) = newest else {
        git.forget(&remote.address, branch)?;
        return Ok(Fetched::Empty);
    };
    git.remember(&commit, &remote.address, branch)?;
    Ok(Fetched::Fetched { commit })
}

fn fetch(git: &Git, address: &str, remote: &RealAddress, reference: &str, fetched: &str) -> Result<Remote, Cause> {
    let update = format!("+{reference}:{fetched}");
    let arguments = ["fetch", "--quiet", "--no-tags", "--no-write-fetch-head", address, &update];
    let failed = git.with_the_remote(address, remote, &arguments)?;
    if failed.status.success() {
        return git.commit(fetched).map(Remote::Newest);
    }
    let output = git.with_the_remote(address, remote, &["ls-remote", "--exit-code", "--heads", address, reference])?;
    match output.status.code() {
        None | Some(0) => Err(git.refusal(&arguments, &failed)),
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
    let mut titles = Vec::new();
    let mut newest = None;
    for commit in commits {
        if let Err(failed) = git.bytes(&[&arguments[..], &[commit.as_str()]].concat()) {
            let title = git.bytes(&["rev-list", "--max-count=1", "--no-commit-header", "--format=%H %s", commit])?;
            titles.push(String::from_utf8_lossy(&title).trim_end().to_string());
            newest.get_or_insert((commit, failed));
        }
    }
    let Some((commit, failed)) = newest else {
        return Ok(());
    };
    let reason = another_format(git, commit)?.unwrap_or(failed);
    let is_the_last_one = titles.len() == 1 && git.commit_at("HEAD")?.as_ref() == Some(commit);
    if is_the_last_one && reason.chain() == NO_SIGNATURE {
        return Err(Cause::new(format!("{NO_SIGNATURE}, {SIGN_THE_LAST_COMMIT}"))
            .during(format!("no allowed key signed the commit {commit} of {place}")));
    }
    Err(reason.during(format!(
        "no allowed key signed these commits of {place}:\n{}\nSign the commits, or switch off the check of signatures. The reason for the first commit",
        titles.join("\n")
    )))
}

fn another_format(git: &Git, commit: &str) -> Result<Option<Cause>, Cause> {
    let content = git.bytes(&["cat-file", "commit", commit])?;
    let content = String::from_utf8_lossy(&content);
    let mut headers = content.lines().take_while(|line| !line.is_empty());
    let Some(signature) = headers.find(|line| line.starts_with("gpgsig")) else {
        return Ok(Some(Cause::new(NO_SIGNATURE)));
    };
    let format = signature.rsplit("-----BEGIN ").next().unwrap_or_default().trim_end_matches('-');
    Ok((format != ALLOWED_FORMAT)
        .then(|| Cause::new(format!("the commit carries a {format}, and only an {ALLOWED_FORMAT} counts"))))
}
{{ end -}}
