{{- define "system" -}}
{{ .Header }}

use std::path::Path;

use {{ .CratePath }}adapter::run_git::Git;
use {{ .CratePath }}adapter::run_git_commits::built;
use {{ .CratePath }}adapter::run_names::quoted;
use {{ .CratePath }}adapter::run_programs::{self, Programs};
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{BuiltCommit, GitBuildMerge};

pub fn read(program: &Path, repository: &Path, request: &GitBuildMerge) -> Result<BuiltCommit, Cause> {
    let programs = &Programs::default();
    let git = Git::new(programs, program, repository)?;
    let ours = git.commit(&request.ours)?;
    let theirs = git.commit(&request.theirs)?;
    if git.holds(&theirs, &ours)? {
        return built(&git, ours);
    }
    if git.holds(&ours, &theirs)? {
        return built(&git, theirs);
    }
    let tree = merged_tree(&git, &ours, &theirs)?;
    let commit = git.commit_tree(&tree, &[&ours, &theirs], &request.message, request.sign)?;
    built(&git, commit)
}

fn merged_tree(git: &Git, ours: &str, theirs: &str) -> Result<String, Cause> {
    let arguments = ["merge-tree", "--write-tree", "--name-only", "--no-messages", "-z", ours, theirs];
    let output = git.finish(&arguments)?;
    let text = String::from_utf8_lossy(&output.stdout);
    let mut words = text.split('\0').filter(|word| !word.is_empty());
    let tree = words.next().unwrap_or_default().to_string();
    match output.status.code() {
        Some(0) => Ok(tree),
        Some(1) => Err(Cause::new(format!(
            "the merge has a conflict in {}",
            words.map(quoted).collect::<Vec<_>>().join(", ")
        ))),
        _ => Err(git.failed(&arguments, run_programs::refusal("git", &output))),
    }
}
{{ end -}}
