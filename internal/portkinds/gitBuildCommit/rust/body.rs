{{- define "system" -}}
{{ .Header }}

use std::path::Path;

use {{ .CratePath }}adapter::run_git::{Difference, Git};
use {{ .CratePath }}adapter::run_git_commits::built;
use {{ .CratePath }}adapter::run_names::{is_hidden, quoted};
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{BuiltCommit, CommitContent, GitBuildCommit};

pub fn read(program: &Path, repository: &Path, request: &GitBuildCommit) -> Result<BuiltCommit, Cause> {
    let programs = &Programs::default();
    let git = Git::new(programs, program, repository)?;
    let parent = git.commit(&request.parent)?;
    let tree = match &request.content {
        CommitContent::WorkingDirectory => tree_of_the_working_directory(&git, &parent)?,
        CommitContent::OldCommit { commit, paths } => tree_with_old_content(&git, &parent, commit, paths)?,
    };
    if tree == git.tree(&parent)? {
        return built(&git, parent);
    }
    let commit = git.commit_tree(&tree, &[&parent], &request.message, request.sign)?;
    built(&git, commit)
}

fn tree_of_the_working_directory(git: &Git, parent: &str) -> Result<String, Cause> {
    git.with_temporary_index(parent, |index| {
        index(&["add", "--all"])?;
        let names = index(&["ls-files", "-z"])?;
        for name in String::from_utf8_lossy(&names).split('\0').filter(|name| is_hidden(name)) {
            index(&["update-index", "--force-remove", "--", name])?;
        }
        Ok(())
    })
}

fn tree_with_old_content(git: &Git, parent: &str, name: &str, paths: &[String]) -> Result<String, Cause> {
    let old = git.commit(name)?;
    let shown = quoted(name);
    if !git.holds(&old, parent)? {
        return Err(Cause::new(format!("{shown} was never part of {parent}")));
    }
    for path in paths {
        let known = |commit: &str| git.text(&["ls-tree", "--full-tree", commit, "--", path.trim_end_matches('/')]);
        if known(parent)?.is_empty() && known(&old)?.is_empty() {
            return Err(Cause::new(format!("{} exists neither now nor in {shown}", quoted(path))));
        }
    }
    let paths: Vec<&str> = paths.iter().map(String::as_str).collect();
    let differences = git.differences(parent, &old, &paths)?;
    if differences.is_empty() {
        return Err(Cause::new(format!("nothing differs from {shown}")));
    }
    git.with_temporary_index(parent, |index| {
        for Difference { name, after, .. } in &differences {
            match after {
                Some((mode, blob)) => {
                    let entry = format!("{mode},{blob},{name}");
                    index(&["update-index", "--add", "--replace", "--cacheinfo", &entry])?;
                }
                None => {
                    index(&["update-index", "--force-remove", "--", name])?;
                }
            }
        }
        Ok(())
    })
}
{{ end -}}
