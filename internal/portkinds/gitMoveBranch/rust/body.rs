{{- define "system" -}}
{{ .Header }}

use std::path::{Path, PathBuf};

use serde::{Deserialize, Serialize};

use {{ .CratePath }}adapter::run_files::Place;
use {{ .CratePath }}adapter::run_git::Git;
use {{ .CratePath }}adapter::run_journal::{FileVersion, Plan, Restore, State, Tracked};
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
        let git = Git {
            programs,
            program: &self.program,
            repository: &self.repository,
        };
        git.refuse_a_part_of_a_repository()?;
        let reference = git
            .text(&["symbolic-ref", "--quiet", "HEAD"])
            .map_err(|_| Cause::new(format!("no branch is checked out in {}", self.repository.display())))?;
        let old = git.commit("HEAD")?;
        let from = git.commit(&self.request.from)?;
        let new = git.commit(&self.request.to)?;
        if !git.holds(&old, &new)? {
            return Err(Cause::new(format!("{new} does not contain the commit {old} of {reference}")));
        }
        replace_files(&git, plan, &from, &new)?;
        let branch = GitBranch {
            program: self.program.clone(),
            repository: self.repository.clone(),
            reference: reference.clone(),
            message: self.request.message.clone(),
        };
        if plan.change_state(programs, State::GitBranch(branch), old.clone().into_bytes(), new.clone().into_bytes())? {
            plan.show(ShownChange {
                action: "move".to_string(),
                target: format!("{reference} in {} to {new}", self.repository.display()),
                before: None,
                after: None,
            });
        }
        let (staged, tree) = (git.text(&["write-tree"])?, git.tree(&new)?);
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

fn replace_files(git: &Git, plan: &mut Plan, from: &str, to: &str) -> Result<(), Cause> {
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
        let new = side(difference.after).map(|(executable, content)| FileVersion {
            mode: if executable { 0o755 } else { 0o644 },
            content,
        });
        plan.replace(Place::new(git.repository, difference.name)?, known, new)?;
    }
    Ok(())
}

impl Tracked for GitBranch {
    fn name(&self) -> String {
        format!("{} in {}", self.reference, self.repository.display())
    }

    fn read(&self, programs: &Programs) -> Result<Vec<u8>, Cause> {
        self.git(programs).commit(&self.reference).map(String::into_bytes)
    }

    fn write(&self, programs: &Programs, from: &[u8], to: &[u8], _file_with_to: &Path) -> Result<(), Cause> {
        let (from, to) = (String::from_utf8_lossy(from), String::from_utf8_lossy(to));
        self.git(programs)
            .bytes(&["update-ref", "-m", &self.message, &self.reference, &to, &from])
            .map(|_| ())
    }
}

impl GitBranch {
    fn git<'a>(&'a self, programs: &'a Programs) -> Git<'a> {
        Git {
            programs,
            program: &self.program,
            repository: &self.repository,
        }
    }
}

impl Tracked for GitIndex {
    fn name(&self) -> String {
        format!("the index of {}", self.repository.display())
    }

    fn read(&self, programs: &Programs) -> Result<Vec<u8>, Cause> {
        let git = self.git(programs);
        let commit = git.commit(&self.reference)?;
        if commit != self.old_commit && commit != self.new_commit {
            return Ok(format!("the index of {commit}").into_bytes());
        }
        git.text(&["write-tree"]).map(String::into_bytes)
    }

    fn write(&self, programs: &Programs, _from: &[u8], to: &[u8], _file_with_to: &Path) -> Result<(), Cause> {
        self.git(programs)
            .bytes(&["read-tree", &String::from_utf8_lossy(to)])
            .map(|_| ())
    }
}

impl GitIndex {
    fn git<'a>(&'a self, programs: &'a Programs) -> Git<'a> {
        Git {
            programs,
            program: &self.program,
            repository: &self.repository,
        }
    }
}
{{ end -}}
