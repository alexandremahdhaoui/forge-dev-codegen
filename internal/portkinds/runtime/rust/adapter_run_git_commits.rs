{{ .Header }}

use std::collections::BTreeMap;

use {{ .CratePath }}adapter::run_git::{regular, Git};
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{BuiltCommit, CommittedFile};

struct Listed {
    name: String,
    executable: bool,
    blob: String,
}

pub fn built(git: &Git, commit: String) -> Result<BuiltCommit, Cause> {
    git.refuse_a_commit_that_git_refuses(&commit)?;
    let list = git.text(&["ls-tree", "-r", "-z", "--full-tree", &commit])?;
    let listed = list
        .split('\0')
        .filter(|line| !line.is_empty())
        .map(read_line)
        .collect::<Result<Vec<Listed>, Cause>>()?;
    let blobs: Vec<&str> = listed.iter().map(|file| file.blob.as_str()).collect();
    let contents = git.contents(&blobs)?;
    let files: BTreeMap<String, CommittedFile> = listed
        .into_iter()
        .zip(contents)
        .map(|(Listed { name, executable, .. }, content)| (name, CommittedFile { executable, content }))
        .collect();
    Ok(BuiltCommit { commit, files })
}

fn read_line(line: &str) -> Result<Listed, Cause> {
    let unknown = || Cause::new(format!("git described {line} in an unknown form"));
    let (facts, name) = line.split_once('\t').ok_or_else(unknown)?;
    let words: Vec<&str> = facts.split(' ').collect();
    let [mode, _, blob] = words.as_slice() else {
        return Err(unknown());
    };
    let (mode, blob) = regular(name, mode, blob)?.ok_or_else(unknown)?;
    Ok(Listed {
        name: name.to_string(),
        executable: mode == "100755",
        blob,
    })
}
