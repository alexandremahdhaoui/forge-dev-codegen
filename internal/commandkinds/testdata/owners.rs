#![allow(clippy::pedantic)]
#[allow(dead_code)]
#[path = "support/sandbox.rs"]
mod sandbox;

use sample_crate::everything::adapter::run_system::RunSystem;
use sample_crate::everything::port::run::Run;
use sample_crate::everything::types::run::{
    Change, FileContent, RemoveManagedFile, RemoveOtherManagedFiles, WriteFile, WriteManagedFile,
};
use sample_crate::everything::types::sample_ports::{SampleChanges, SampleSettings};

const MODE: u32 = 0o644;
const STATE: &str = "cat state/written.json directory/theirs 2> /dev/null || echo missing";

type Fill = fn(&mut SampleChanges);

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
        program: "sh".into(),
    });
    fill(&mut changes);
    changes.into_list()
}

fn only_the_first_list_changes(sandbox: &sandbox::Sandbox) -> Vec<Change> {
    changes_below(sandbox, "directory", |changes| {
        changes.remove_other_managed_files_in_directory(RemoveOtherManagedFiles {
            keep: vec!["theirs".to_string()],
            owners: vec!["first list".to_string()],
            unchanged_owners: vec!["second list".to_string()],
            unchanged_owners_hint: "Start the command without --only".to_string(),
        });
    })
}

fn run(sandbox: &sandbox::Sandbox, changes: Vec<Change>) -> Result<(), String> {
    RunSystem::new(sandbox.path("state"))
        .check(changes)
        .and_then(|checked| checked.perform())
        .map(|_| ())
        .map_err(|error| sandbox.chain(&error))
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
    let scenarios: [(&str, &str, &str, Fill); 6] = [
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

    for (name, given, directory, fill) in scenarios {
        for is_first in [true, false] {
            let sandbox = sandbox_with_a_file_of_the_second_list();
            sandbox.run(given);
            let before = sandbox.run(STATE);

            let mut changes = only_the_first_list_changes(&sandbox);
            let position = if is_first { 0 } else { changes.len() };
            changes.splice(position..position, changes_below(&sandbox, directory, fill));

            let refusal = run(&sandbox, changes).expect_err(name);
            let expected = "cannot change SANDBOX/directory/theirs, because it belongs to second list. Start the command without --only";
            assert!(refusal.ends_with(expected), "{name}: {refusal}");
            assert_eq!(sandbox.run(STATE), before, "{name}");
        }
    }
}

#[test]
fn a_file_of_an_unchanged_owner_can_get_another_owner_while_the_wanted_content_is_the_same() {
    for content in ["old", "edited"] {
        let sandbox = sandbox_with_a_file_of_the_second_list();
        sandbox.run(&format!("printf {content} > directory/theirs"));

        let mut changes = changes_below(&sandbox, "directory", |changes| {
            changes.write_managed_file_in_directory(managed("theirs", "old", "first list"));
        });
        changes.extend(only_the_first_list_changes(&sandbox));
        run(&sandbox, changes).unwrap();

        assert_eq!(sandbox.run("cat directory/theirs"), content);
        assert_eq!(sandbox.run("grep -c 'first list' state/written.json"), "1");
    }
}
