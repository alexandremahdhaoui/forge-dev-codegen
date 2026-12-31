{{- define "system" -}}
{{ .Header }}

use std::path::Path;

use {{ .CratePath }}adapter::run_git::Git;
use {{ .CratePath }}adapter::run_git_commits::built;
use {{ .CratePath }}adapter::run_names::{path_below, quoted};
use {{ .CratePath }}adapter::run_programs::{self, Programs};
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{BuiltCommit, GitBuildMerge};

pub fn read(directory: &Path, program: &Path, request: &GitBuildMerge) -> Result<BuiltCommit, Cause> {
    let programs = &Programs::default();
    let repository = path_below(directory, &request.path)?;
    let git = Git::new(programs, program, &repository)?;
    let ours = git.commit(&request.ours)?;
    let theirs = git.commit(&request.theirs)?;
    if git.holds(&theirs, &ours)? {
        return built(&git, ours);
    }
    if git.holds(&ours, &theirs)? {
        return built(&git, theirs);
    }
    if git.shared_commits(&ours, &theirs)?.is_empty() {
        return Err(Cause::new("the two branches have no common history".to_string()));
    }
    let tree = merged_tree(&git, program, &ours, &theirs)?;
    let commit = git.commit_tree(&tree, &[&ours, &theirs], &request.message, request.sign)?;
    built(&git, commit)
}

fn merged_tree(git: &Git, program: &Path, ours: &str, theirs: &str) -> Result<String, Cause> {
    let arguments = ["merge-tree", "--write-tree", "--name-only", "--no-messages", "-z", ours, theirs];
    let output = git.finish(&arguments)?;
    let text = String::from_utf8_lossy(&output.stdout);
    let mut words = text.split('\0').filter(|word| !word.is_empty());
    let tree = words.next().unwrap_or_default().to_string();
    match output.status.code() {
        Some(0) => Ok(tree),
        Some(1) => {
            let mut names: Vec<String> = words.map(|word| quoted(name_of_the_user(word, [ours, theirs]))).collect();
            names.dedup();
            Err(Cause::new(format!("the merge has a conflict in {}", names.join(", "))))
        }
        _ => Err(git.failed(&arguments, run_programs::refusal(&program.display().to_string(), &output))),
    }
}

fn name_of_the_user<'a>(name: &'a str, commits: [&str; 2]) -> &'a str {
    name.rsplit_once('~')
        .filter(|(_, commit)| commits.contains(commit))
        .map_or(name, |(name, _)| name)
}
{{ end -}}
