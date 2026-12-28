{{- define "system" -}}
{{ .Header }}

use std::collections::BTreeSet;
use std::path::{Path, PathBuf};

use serde::{Deserialize, Serialize};

use {{ .CratePath }}adapter::run_files::Place;
use {{ .CratePath }}adapter::run_git::{Difference, Git};
use {{ .CratePath }}adapter::run_journal::{Plan, Restore, State, Tracked};
use {{ .CratePath }}adapter::run_names::{quoted, quoted_path};
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{GitMoveBranchChange, ShownChange};

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct GitBranch {
    program: PathBuf,
    repository: PathBuf,
    reference: String,
    message: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct GitIndex {
    program: PathBuf,
    repository: PathBuf,
    reference: String,
    old_commit: String,
    new_commit: String,
}

impl Restore for GitMoveBranchChange {
    fn plan(&self, programs: &Programs, plan: &mut Plan) -> Result<(), Cause> {
        let git = Git::new(programs, &self.program, &self.repository)?;
        let repository = quoted_path(&self.repository);
        git.refuse_a_part_of_a_repository()?;
        git.refuse_an_open_merge()?;
        let reference = git
            .text(&["symbolic-ref", "--quiet", "HEAD"])
            .map_err(|_| Cause::new(format!("no branch is checked out in {repository}")))?;
        let old = git.commit("HEAD")?;
        let from = git.commit(&self.request.from)?;
        let new = git.commit(&self.request.to)?;
        if !git.holds(&old, &new)? {
            return Err(Cause::new(format!("{new} does not contain the commit {old} of {reference}")));
        }
        git.refuse_a_commit_that_git_refuses(&new)?;
        replace_files(&git, plan, &self.repository, &from, &new)?;
        let branch = GitBranch {
            program: self.program.clone(),
            repository: self.repository.clone(),
            reference: reference.clone(),
            message: self.request.message.clone(),
        };
        if plan.change_state(programs, State::GitBranch(branch), old.clone().into_bytes(), new.clone().into_bytes())? {
            let target = format!("{repository}: {} to {new}", quoted(&reference));
            plan.show(ShownChange::without_content("move the branch in", target));
            for name in git.files_left_by_runs(&from)? {
                let target = format!("{} out of the commit in {repository}", quoted(&name));
                plan.show(ShownChange::without_content("leave", target));
            }
        }
        let (staged, tree) = (git.tree_of_the_index()?, git.tree(&new)?);
        for (name, version) in versions_only_in_the_index(&git, &staged, [&old, &from, &new])? {
            let kind = if version.is_some() { "version" } else { "removal" };
            let target = format!("the staged {kind} of {} in {repository}", quoted(&name));
            plan.show(ShownChange {
                before: version,
                ..ShownChange::without_content("forget", target)
            });
        }
        let index = GitIndex {
            program: self.program.clone(),
            repository: self.repository.clone(),
            reference,
            old_commit: old,
            new_commit: new,
        };
        plan.change_state(programs, State::GitIndex(index), staged.into_bytes(), tree.into_bytes())?;
        Ok(())
    }
}

type Version = Option<Vec<u8>>;

fn versions_only_in_the_index(git: &Git, staged: &str, commits: [&str; 3]) -> Result<Vec<(String, Version)>, Cause> {
    let [first, others @ ..] = commits;
    let mut lost = git.differences(first, staged, &[])?;
    for commit in others {
        let differences = git.differences(commit, staged, &[])?;
        let names: BTreeSet<String> = differences.into_iter().map(|difference| difference.name).collect();
        lost.retain(|difference| names.contains(&difference.name));
    }
    let blobs: Vec<&str> = lost.iter().filter_map(|Difference { after, .. }| Some(after.as_ref()?.1.as_str())).collect();
    let mut contents = git.contents(&blobs)?.into_iter();
    let versions = lost.iter().map(|Difference { name, after, .. }| {
        let version = after.as_ref().and_then(|_| contents.next());
        (name.clone(), version)
    });
    Ok(versions.collect())
}

fn replace_files(git: &Git, plan: &mut Plan, repository: &Path, from: &str, to: &str) -> Result<(), Cause> {
    let differences = git.differences(from, to, &[])?;
    let blobs = |side: &Option<(String, String)>| side.iter().map(|(_, blob)| blob.clone()).collect::<Vec<_>>();
    let wanted: Vec<String> = differences
        .iter()
        .flat_map(|difference| [blobs(&difference.before), blobs(&difference.after)].concat())
        .collect();
    let wanted: Vec<&str> = wanted.iter().map(String::as_str).collect();
    let mut contents = git.contents(&wanted)?.into_iter();
    for difference in differences {
        let mut side = |facts: Option<(String, String)>| facts.and_then(|(mode, _)| Some((mode == "100755", contents.next()?)));
        let known = side(difference.before);
        let new = side(difference.after);
        plan.replace(Place::new(repository, difference.name)?, known, new)?;
    }
    Ok(())
}

impl Tracked for GitBranch {
    fn name(&self) -> String {
        format!("{} in {}", quoted(&self.reference), quoted_path(&self.repository))
    }

    fn read(&self, programs: &Programs) -> Result<Vec<u8>, Cause> {
        self.git(programs)?.commit(&self.reference).map(String::into_bytes)
    }

    fn write(&self, programs: &Programs, from: &[u8], to: &[u8], _file_with_to: &Path) -> Result<(), Cause> {
        let (from, to) = (String::from_utf8_lossy(from), String::from_utf8_lossy(to));
        self.git(programs)?
            .bytes(&["update-ref", "-m", &self.message, &self.reference, &to, &from])
            .map(|_| ())
    }
}

impl GitBranch {
    fn git<'a>(&'a self, programs: &'a Programs) -> Result<Git<'a>, Cause> {
        Git::new(programs, &self.program, &self.repository)
    }
}

impl Tracked for GitIndex {
    fn name(&self) -> String {
        format!("the index of {}", quoted_path(&self.repository))
    }

    fn read(&self, programs: &Programs) -> Result<Vec<u8>, Cause> {
        let git = self.git(programs)?;
        let commit = git.commit(&self.reference)?;
        if commit != self.old_commit && commit != self.new_commit {
            return Ok(format!("the index of {commit}").into_bytes());
        }
        git.tree_of_the_index().map(String::into_bytes)
    }

    fn write(&self, programs: &Programs, _from: &[u8], to: &[u8], _file_with_to: &Path) -> Result<(), Cause> {
        self.git(programs)?
            .bytes(&["read-tree", &String::from_utf8_lossy(to)])
            .map(|_| ())
    }
}

impl GitIndex {
    fn git<'a>(&'a self, programs: &'a Programs) -> Result<Git<'a>, Cause> {
        Git::new(programs, &self.program, &self.repository)
    }
}
{{ end -}}
