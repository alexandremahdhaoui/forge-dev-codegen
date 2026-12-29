#![allow(clippy::pedantic)]
#[allow(dead_code)]
#[path = "support/sandbox.rs"]
mod sandbox;

use sample_crate::everything::adapter::run_system::RunSystem;
use sample_crate::everything::port::run::Run;
use sample_crate::everything::types::run::{
    FileContent, RemoveManagedFile, RemoveOtherManagedFiles, WriteFile, WriteManagedFile,
};
use sample_crate::everything::types::sample_ports::{SampleChanges, SampleSettings};

const MODE: u32 = 0o644;

type Change = fn(&mut SampleChanges);

fn managed(path: &str, content: &str, owner: &str) -> WriteManagedFile {
    WriteManagedFile {
        path: path.to_string(),
        mode: MODE,
        content: content.as_bytes().to_vec(),
        owner: owner.to_string(),
    }
}

fn only_the_first_list_changes() -> RemoveOtherManagedFiles {
    RemoveOtherManagedFiles {
        keep: vec!["theirs".to_string()],
        owners: vec!["first list".to_string()],
        unchanged_owners: vec!["second list".to_string()],
    }
}

fn run(sandbox: &sandbox::Sandbox, fill: impl Fn(&mut SampleChanges)) -> Result<(), String> {
    let settings = SampleSettings {
        directory: sandbox.path("directory"),
        program: "sh".into(),
        repository: sandbox.path("repository"),
    };
    let mut changes = SampleChanges::new(&settings);
    fill(&mut changes);
    RunSystem::new(sandbox.path("state"))
        .check(changes.into_list())
        .and_then(|checked| checked.perform())
        .map(|_| ())
        .map_err(|error| sandbox.chain(&error))
}

#[test]
fn no_change_touches_a_file_of_an_unchanged_owner() {
    let changes: [(&str, Change); 3] = [
        ("writeManagedFile", |changes| {
            changes.write_managed_file_in_directory(managed("theirs", "new", "first list"));
        }),
        ("removeManagedFile", |changes| {
            changes.remove_managed_file_in_directory(RemoveManagedFile { path: "theirs".to_string() });
        }),
        ("writeFile", |changes| {
            changes.write_file_in_directory(WriteFile {
                path: "theirs".to_string(),
                mode: MODE,
                content: b"new".to_vec(),
                known: Some(FileContent { mode: MODE, content: b"old".to_vec() }),
            });
        }),
    ];

    for (kind, change) in changes {
        for is_first in [true, false] {
            let sandbox = sandbox::Sandbox::new();
            run(&sandbox, |changes| {
                changes.write_managed_file_in_directory(managed("theirs", "old", "second list"));
            })
            .unwrap();
            let record = sandbox.run("cat state/written.json");

            let refusal = run(&sandbox, |changes| {
                if is_first {
                    change(changes);
                }
                changes.remove_other_managed_files_in_directory(only_the_first_list_changes());
                if !is_first {
                    change(changes);
                }
            })
            .expect_err(kind);

            let expected = "cannot change SANDBOX/directory/theirs, because it belongs to second list. Start the command again and include second list";
            assert!(refusal.ends_with(expected), "{kind}: {refusal}");
            assert_eq!(sandbox.run("cat directory/theirs"), "old", "{kind}");
            assert_eq!(sandbox.run("cat state/written.json"), record, "{kind}");
        }
    }
}

#[test]
fn an_equal_file_of_an_unchanged_owner_can_get_another_owner() {
    let sandbox = sandbox::Sandbox::new();
    run(&sandbox, |changes| {
        changes.write_managed_file_in_directory(managed("theirs", "old", "second list"));
    })
    .unwrap();

    run(&sandbox, |changes| {
        changes.write_managed_file_in_directory(managed("theirs", "old", "first list"));
        changes.remove_other_managed_files_in_directory(only_the_first_list_changes());
    })
    .unwrap();

    assert_eq!(sandbox.run("cat directory/theirs"), "old");
    assert_eq!(sandbox.run("grep -c 'first list' state/written.json"), "1");
}
