#![allow(clippy::pedantic)]
#[allow(dead_code)]
#[path = "support/sandbox.rs"]
mod sandbox;

use sample_crate::everything::adapter::run_system::RunSystem;
use sample_crate::everything::port::run::Run;
use sample_crate::everything::types::run::{
    Change, FileContent, GitClone, GitMoveBranch, RemoveManagedFile, RemoveOtherManagedFiles, WriteFile, WriteManagedFile,
};
use sample_crate::everything::types::sample_ports::{SampleChanges, SampleSettings};

const MODE: u32 = 0o644;
const STATE: &str = "cat state/written.json directory/theirs 2> /dev/null || echo missing";
const THEIRS: &str = "grep -A 3 '\"name\": \"theirs\"' state/written.json; stat -c '%a %i' directory/theirs || echo missing; cat directory/theirs || true";
const REFUSAL: &str =
    "cannot change SANDBOX/directory/theirs, because it belongs to second list. Start the command without --only";
const LEFT: &str = "error: SANDBOX/directory/theirs stays as it is, because it belongs to second list. Start the command without --only";

type Fill = fn(&mut SampleChanges);

const CHANGES_OF_THEIR_FILE: [(&str, &str, &str, Fill); 6] = [
    ("writeManagedFile", "true", "directory", |changes| {
        changes.write_managed_file_in_directory(managed("theirs", "new", "first list"));
    }),
    ("removeManagedFile", "true", "directory", |changes| {
        changes.remove_managed_file_in_directory(RemoveManagedFile { path: "theirs".to_string() });
    }),
    ("writeFile", "true", "directory", |changes| {
        changes.write_file_in_directory(written("theirs"));
    }),
    ("removeManagedFile of a missing file", "rm directory/theirs", "directory", |changes| {
        changes.remove_managed_file_in_directory(RemoveManagedFile { path: "theirs".to_string() });
    }),
    ("writeFile through the parent directory", "true", "", |changes| {
        changes.write_file_in_directory(written("directory/theirs"));
    }),
    ("writeManagedFile of a missing file through the parent directory", "rm directory/theirs", "", |changes| {
        changes.write_managed_file_in_directory(managed("directory/theirs", "new", "first list"));
    }),
];

fn managed(path: &str, content: &str, owner: &str) -> WriteManagedFile {
    WriteManagedFile {
        path: path.to_string(),
        mode: MODE,
        content: content.as_bytes().to_vec(),
        owner: owner.to_string(),
    }
}

fn written(path: &str) -> WriteFile {
    WriteFile {
        path: path.to_string(),
        mode: MODE,
        content: b"new".to_vec(),
        known: Some(FileContent { mode: MODE, content: b"old".to_vec() }),
    }
}

fn changes_below(sandbox: &sandbox::Sandbox, directory: &str, fill: Fill) -> Vec<Change> {
    let mut changes = SampleChanges::new(&SampleSettings {
        directory: sandbox.path(directory),
        program: "git".into(),
    });
    fill(&mut changes);
    changes.into_list()
}

fn only_the_first_list(keep: &[&str]) -> RemoveOtherManagedFiles {
    RemoveOtherManagedFiles {
        keep: keep.iter().map(|path| path.to_string()).collect(),
        owners: vec!["first list".to_string()],
        unchanged_owners: vec!["second list".to_string()],
        unchanged_owners_hint: "Start the command without --only".to_string(),
    }
}

fn only_the_first_list_changes(sandbox: &sandbox::Sandbox) -> Vec<Change> {
    changes_below(sandbox, "directory", |changes| {
        changes.remove_other_managed_files_in_directory(only_the_first_list(&["theirs", "ours"]));
    })
}

fn run(sandbox: &sandbox::Sandbox, changes: Vec<Change>) -> Result<(Vec<String>, Vec<String>), String> {
    let checked = RunSystem::new(sandbox.path("state"))
        .check(changes)
        .map_err(|error| sandbox.chain(&error))?;
    let shown = checked.show().into_iter();
    let shown = shown.map(|change| sandbox.shown(&change.action, &change.target, change.before, change.after));
    let shown = shown.map(|line| line.trim_end().to_string()).collect();
    let failures = checked.failures().iter().map(|text| sandbox.hidden(text)).collect();
    checked.perform().map_err(|error| sandbox.chain(&error))?;
    Ok((shown, failures))
}

fn sandbox_with_a_file_of_the_second_list() -> sandbox::Sandbox {
    let sandbox = sandbox::Sandbox::new();
    let changes = changes_below(&sandbox, "directory", |changes| {
        changes.write_managed_file_in_directory(managed("theirs", "old", "second list"));
    });
    run(&sandbox, changes).unwrap();
    sandbox
}

#[test]
fn no_change_touches_a_file_of_an_unchanged_owner() {
    for (name, given, directory, fill) in CHANGES_OF_THEIR_FILE {
        for is_first in [true, false] {
            let sandbox = sandbox_with_a_file_of_the_second_list();
            sandbox.run(given);
            let before = sandbox.run(STATE);

            let mut changes = only_the_first_list_changes(&sandbox);
            let position = if is_first { 0 } else { changes.len() };
            changes.splice(position..position, changes_below(&sandbox, directory, fill));

            let refusal = run(&sandbox, changes).expect_err(name);
            assert!(refusal.ends_with(REFUSAL), "{name}: {refusal}");
            assert_eq!(sandbox.run(STATE), before, "{name}");
        }
    }
}

#[test]
fn a_forced_run_leaves_a_file_of_an_unchanged_owner_and_performs_every_other_change() {
    for (name, given, directory, fill) in CHANGES_OF_THEIR_FILE {
        for is_first in [true, false] {
            let sandbox = sandbox_with_a_file_of_the_second_list();
            sandbox.run(given);
            let before = sandbox.run(THEIRS);

            let mut changes = changes_below(&sandbox, "directory", |changes| {
                changes.write_managed_file_in_directory(managed("ours", "hello", "first list"));
                changes.force(true);
            });
            changes.extend(only_the_first_list_changes(&sandbox));
            let position = if is_first { 0 } else { changes.len() };
            changes.splice(position..position, changes_below(&sandbox, directory, fill));

            let created = "create managed SANDBOX/directory/ours: nothing becomes hello";
            for expected in [vec![LEFT, created], vec![LEFT]] {
                let (shown, failures) = run(&sandbox, changes.clone()).expect(name);
                assert_eq!(shown, expected, "{name}");
                assert_eq!(failures, ["SANDBOX/directory/theirs was not changed"], "{name}");
                assert_eq!(sandbox.run(THEIRS), before, "{name}");
                assert_eq!(sandbox.run("cat directory/ours"), "hello", "{name}");
                assert_eq!(sandbox.run("grep -c checksum state/written.json"), "2", "{name}");
            }
        }
    }
}

#[test]
fn a_forced_run_reports_nothing_about_a_file_of_an_unchanged_owner_that_nobody_else_wants() {
    let sandbox = sandbox_with_a_file_of_the_second_list();
    let before = sandbox.run(STATE);

    let changes = changes_below(&sandbox, "directory", |changes| {
        changes.remove_other_managed_files_in_directory(only_the_first_list(&[]));
        changes.force(true);
    });

    assert_eq!(run(&sandbox, changes).unwrap(), (vec![], vec![]));
    assert_eq!(sandbox.run(STATE), before);
}

#[test]
fn a_forced_run_refuses_a_repository_that_would_miss_the_file_of_an_unchanged_owner() {
    let scenarios: [(&str, &str, Fill); 2] = [
        ("gitClone", "rm directory/theirs", |changes| {
            changes.git_clone_in_directory(GitClone {
                address: "/nowhere".to_string(),
                path: "directory/theirs".to_string(),
            });
        }),
        (
            "gitMoveBranch",
            "cd directory; git init --quiet --initial-branch main; git add .; git commit --quiet --message one
             git switch --quiet --create next; printf new > theirs; git commit --quiet --all --message two; git switch --quiet main",
            |changes| {
                changes.git_move_branch_in_directory(GitMoveBranch {
                    path: "directory".to_string(),
                    from: "HEAD".to_string(),
                    to: "next".to_string(),
                    message: "move".to_string(),
                });
            },
        ),
    ];

    for (name, given, fill) in scenarios {
        let sandbox = sandbox_with_a_file_of_the_second_list();
        sandbox.run(given);
        let before = sandbox.run(STATE);

        let mut changes = changes_below(&sandbox, "", fill);
        changes.extend(changes_below(&sandbox, "directory", |changes| {
            changes.remove_other_managed_files_in_directory(only_the_first_list(&[]));
            changes.force(true);
        }));

        let refusal = run(&sandbox, changes).expect_err(name);
        assert!(refusal.ends_with(REFUSAL), "{name}: {refusal}");
        assert_eq!(sandbox.run(STATE), before, "{name}");
    }
}

#[test]
fn a_file_of_an_unchanged_owner_can_get_another_owner_while_the_wanted_content_is_the_same() {
    for content in ["old", "edited"] {
        for is_forced in [false, true] {
            let sandbox = sandbox_with_a_file_of_the_second_list();
            sandbox.run(&format!("printf {content} > directory/theirs"));

            let mut changes = changes_below(&sandbox, "directory", |changes| {
                changes.write_managed_file_in_directory(managed("theirs", "old", "first list"));
            });
            changes.extend(only_the_first_list_changes(&sandbox));
            changes.push(Change::Force(is_forced));

            assert_eq!(run(&sandbox, changes).unwrap(), (vec![], vec![]));
            assert_eq!(sandbox.run("cat directory/theirs"), content);
            assert_eq!(sandbox.run("grep -c 'first list' state/written.json"), "1");
        }
    }
}
