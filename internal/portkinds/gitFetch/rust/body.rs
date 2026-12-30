{{- define "system" -}}
{{ .Header }}

use std::collections::BTreeSet;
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
const STARTS_OF_A_COMMIT: [&str; 4] = ["commit", "cherry-pick: ", "revert: ", "am: "];
const PARTS_OF_A_COMMIT: [&str; 7] = [
    "(pick): ",
    "(reword): ",
    "(edit): ",
    "(squash): ",
    "(fixup): ",
    "(continue): ",
    ": Merge made by ",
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
    let head = git.head()?;
    let own = own_commits(&git, request, head.as_deref(), newest.as_deref())?;
    let memory = if own.is_empty() { Memory::default() } else { Memory::of(&git, request)? };
    if memory.has_a_lost_commit(&git, &own, newest.as_deref())? {
        return Ok(Fetched::Rewritten);
    }
    let here = format!("the checked out branch in {}", quoted_path(&repository));
    let there = format!("{} at {}", quoted(branch), quoted(address));
    if let Some(commit) = own.iter().find(|commit| !memory.made_here.contains(*commit)) {
        return Err(Cause::new(format!(
            "{here} holds the commit {commit}, {there} does not hold the commit, and nothing proves that this computer made the commit. Perhaps somebody removed the commit there. Read the commit with git show {commit}, and push the branch with git push only if the commit may come back"
        )));
    }
    let Some(commit) = newest else {
        return Ok(Fetched::Empty);
    };
    if let Some(signers) = &request.allowed_signers {
        let new = git.commits_without(&[&commit], head.as_deref())?;
        refuse_a_commit_without_a_known_signature(&git, &new, &there, signers)?;
        refuse_a_commit_without_a_known_signature(&git, &own, &here, signers)?;
    }
    git.remember(&commit, address, branch)?;
    Ok(Fetched::Fetched { commit })
}

fn own_commits(git: &Git, request: &GitFetch, head: Option<&str>, newest: Option<&str>) -> Result<Vec<String>, Cause> {
    let Some(head) = head else {
        return Ok(Vec::new());
    };
    if let Some(newest) = newest {
        let is_unknown = git.known_commit(&request.address, &request.branch)?.is_none();
        if is_unknown && git.shared_commits(head, newest)?.is_empty() {
            return Ok(Vec::new());
        }
    }
    git.commits_without(&[head], newest)
}

#[derive(Default)]
struct Memory {
    of_the_remotes: BTreeSet<String>,
    made_here: BTreeSet<String>,
}

impl Memory {
    fn of(git: &Git, request: &GitFetch) -> Result<Self, Cause> {
        let mut memory = Self::default();
        memory.of_the_remotes.extend(git.known_commit(&request.address, &request.branch)?);
        let references = git.text(&["for-each-ref", "--format=%(objectname) %(refname)", "refs/remotes"])?;
        for (commit, reference) in references.lines().filter_map(|line| line.split_once(' ')) {
            if is_the_branch_of_a_remote(reference, &request.branch) {
                memory.of_the_remotes.insert(commit.to_string());
            }
        }
        let format = "--format=%H%x00%gD%x00%gs";
        let log = git.bytes(&["log", "--walk-reflogs", "--all", "--no-show-signature", format])?;
        for line in String::from_utf8_lossy(&log).lines() {
            let words: Vec<&str> = line.splitn(3, '\0').collect();
            let [commit, entry, action] = words.as_slice() else {
                continue;
            };
            let reference = entry.rsplit_once('@').map_or(*entry, |(reference, _)| reference);
            if is_the_branch_of_a_remote(reference, &request.branch) {
                memory.of_the_remotes.insert((*commit).to_string());
            }
            if makes_a_commit(action) {
                memory.made_here.insert((*commit).to_string());
            }
        }
        Ok(memory)
    }

    fn has_a_lost_commit(&self, git: &Git, own: &[String], newest: Option<&str>) -> Result<bool, Cause> {
        if self.of_the_remotes.is_empty() {
            return Ok(false);
        }
        let remembered: Vec<&str> = self.of_the_remotes.iter().map(String::as_str).collect();
        let lost: BTreeSet<String> = git.commits_without(&remembered, newest)?.into_iter().collect();
        Ok(own.iter().any(|commit| lost.contains(commit)))
    }
}

fn is_the_branch_of_a_remote(reference: &str, branch: &str) -> bool {
    let name = reference.strip_prefix("refs/remotes/").and_then(|name| name.split_once('/'));
    name.is_some_and(|(_, name)| name == branch)
}

fn makes_a_commit(action: &str) -> bool {
    STARTS_OF_A_COMMIT.iter().any(|start| action.starts_with(start))
        || PARTS_OF_A_COMMIT.iter().any(|part| action.contains(part))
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
