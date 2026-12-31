#![allow(clippy::pedantic)]
#[allow(dead_code)]
#[path = "support/sandbox.rs"]
mod sandbox;

use sample_crate::everything::adapter::run_system::RunSystem;
use sample_crate::everything::adapter::sample_reads_system::SampleReadsSystem;
use sample_crate::everything::port::run::Run;
use sample_crate::everything::port::sample_reads::SampleReads;
use sample_crate::everything::types::run::{
    Change, FileContent, GitBuildMerge, GitClone, GitMoveBranch, RemoveManagedFile, RemoveOtherManagedFiles, WriteFile,
    WriteManagedFile,
};
use sample_crate::everything::types::sample_ports::{SampleChanges, SampleSettings};

const MODE: u32 = 0o644;
const STATE: &str = "cat state/written.json directory/theirs 2> /dev/null || echo missing";
const THEIRS: &str = "grep -A 3 '\"name\": \"theirs\"' state/written.json; stat -c '%a %i' directory/theirs || echo missing; cat directory/theirs || true";
const CONTENT_OF_THE_STATE: &str = "test -e state && echo $(find state | LC_ALL=C sort) || echo missing";
const HINT: &str = "Start the command without --only";
const NOT_CHANGED: &str = "SANDBOX/directory/theirs was not changed";
const REFUSAL: &str =
    "cannot change SANDBOX/directory/theirs, because it belongs to second list. Start the command without --only";
const LEFT: &str = "error: SANDBOX/directory/theirs stays as it is, because it belongs to second list. Start the command without --only";
const WITHOUT_OWNER: &str = "cannot find second list, but its files are still installed. Add second list again, or delete the files: SANDBOX/directory/theirs";
const LEFT_WITHOUT_OWNER: &str = "error: SANDBOX/directory/theirs stays as it is, because it belongs to second list. The command cannot find second list. Add second list again, or delete the file";
const REFUSAL_WITHOUT_OWNER: &str = "cannot change SANDBOX/directory/theirs, because it belongs to second list. The command cannot find second list. Add second list again, or remove the file from this repository with a commit";
const REMOVE_THE_FILE_WITH_A_COMMIT: &str = "cd directory; git rm --quiet theirs; git commit --quiet --message three
    git switch --quiet --force-create next; printf hello > ours; git add ours; git commit --quiet --message four; git switch --quiet main";
const BEHIND_A_SYMLINK: &str =
    "SANDBOX/directory/deep is a symlink, and a directory is needed there, move the symlink away and start the command again";
const REPLACED: &str =
    "SANDBOX/directory leads to another directory now, so each installed file below it counts as edited by the user";
const A_REPOSITORY_NEEDS_THE_FILE: &str =
    ". --force changes nothing here, because a repository without one of its files looks like an edit of the user";

type Fill = fn(&mut SampleChanges);

const CHANGES_OF_THEIR_FILE: [(&str, &str, &str, Fill); 6] = [
    ("writeManagedFile", "true", "directory", |changes| {
        changes.write_managed_file_in_directory(managed("theirs", "new", "first list"));
    }),
    ("removeManagedFile", "true", "directory", |changes| {
        changes.remove_managed_file_in_directory(removed("theirs", "first list"));
    }),
    ("writeFile", "true", "directory", |changes| {
        changes.write_file_in_directory(written("theirs"));
    }),
    ("removeManagedFile of a missing file", "rm directory/theirs", "directory", |changes| {
        changes.remove_managed_file_in_directory(removed("theirs", "first list"));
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

fn removed(path: &str, owner: &str) -> RemoveManagedFile {
    RemoveManagedFile {
        path: path.to_string(),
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

fn changes_below(sandbox: &sandbox::Sandbox, directory: &str, fill: impl FnOnce(&mut SampleChanges)) -> Vec<Change> {
    let mut changes = SampleChanges::new(&SampleSettings {
        directory: sandbox.path(directory),
        program: "git".into(),
        signers_directory: sandbox.path(""),
    });
    fill(&mut changes);
    changes.into_list()
}

fn only_the_first_list(keep: &[&str]) -> RemoveOtherManagedFiles {
    RemoveOtherManagedFiles {
        keep: keep.iter().map(|path| path.to_string()).collect(),
        owners: vec!["first list".to_string()],
    }
}

fn leave_the_second_list(changes: &mut SampleChanges, keep: &[&str]) {
    changes.remove_other_managed_files_in_directory(only_the_first_list(keep));
    changes.leave_files_of("second list", HINT);
}

fn only_the_first_list_changes(sandbox: &sandbox::Sandbox) -> Vec<Change> {
    changes_below(sandbox, "directory", |changes| leave_the_second_list(changes, &["theirs", "ours"]))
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
                assert_eq!(failures, [NOT_CHANGED], "{name}");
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
        leave_the_second_list(changes, &[]);
        changes.force(true);
    });

    assert_eq!(run(&sandbox, changes).unwrap(), (vec![], vec![]));
    assert_eq!(sandbox.run(STATE), before);
}

#[test]
fn no_change_touches_an_installed_file_of_an_owner_that_nobody_named() {
    for (name, given, directory, fill) in CHANGES_OF_THEIR_FILE {
        let sandbox = sandbox_with_a_file_of_the_second_list();
        sandbox.run(given);
        let before = sandbox.run(THEIRS);
        let changes = |is_forced: bool| {
            let mut changes = changes_below(&sandbox, directory, fill);
            changes.extend(changes_below(&sandbox, "directory", |changes| {
                changes.write_managed_file_in_directory(managed("ours", "hello", "first list"));
                changes.force(is_forced);
            }));
            changes
        };

        if given != "true" {
            run(&sandbox, changes(false)).expect(name);
            continue;
        }

        let refusal = run(&sandbox, changes(false)).expect_err(name);
        assert!(refusal.ends_with(WITHOUT_OWNER), "{name}: {refusal}");
        assert_eq!(sandbox.run(THEIRS), before, "{name}");
        assert_eq!(sandbox.run("ls directory"), "theirs", "{name}");

        let (shown, failures) = run(&sandbox, changes(true)).expect(name);
        assert_eq!(shown, [LEFT_WITHOUT_OWNER, "create managed SANDBOX/directory/ours: nothing becomes hello"], "{name}");
        assert_eq!(failures, [NOT_CHANGED], "{name}");
        assert_eq!(sandbox.run(THEIRS), before, "{name}");
    }
}

#[test]
fn a_forced_run_leaves_the_file_when_something_else_stands_at_its_place() {
    let in_the_way = ["mkdir directory/theirs", "ln -s ours directory/theirs"];
    for (given, is_named) in in_the_way.iter().flat_map(|given| [(given, true), (given, false)]) {
        let sandbox = sandbox_with_a_file_of_the_second_list();
        sandbox.run(&format!("rm directory/theirs; {given}"));
        let before = sandbox.run("ls -l directory; cat state/written.json");
        let changes = changes_below(&sandbox, "directory", |changes| {
            changes.write_managed_file_in_directory(managed("theirs", "new", "first list"));
            if is_named {
                changes.leave_files_of("second list", HINT);
            }
            changes.force(true);
        });

        let (shown, failures) = run(&sandbox, changes).unwrap();
        assert_eq!(shown, [if is_named { LEFT } else { LEFT_WITHOUT_OWNER }], "{given}");
        assert_eq!(failures, [NOT_CHANGED], "{given}");
        assert_eq!(sandbox.run("ls -l directory; cat state/written.json"), before, "{given}");
    }
}

#[test]
fn a_new_owner_with_another_spelling_of_the_path_replaces_the_present_entry() {
    for (first, second) in [(("", "directory/theirs"), ("directory", "theirs")), (("link", "theirs"), ("directory", "theirs"))] {
        let sandbox = sandbox::Sandbox::new();
        sandbox.run("mkdir directory; ln -s directory link");
        let write = |(directory, path): (&str, &str), owner: &str| {
            changes_below(&sandbox, directory, |changes| changes.write_managed_file_in_directory(managed(path, "old", owner)))
        };
        run(&sandbox, write(first, "first list")).unwrap();

        let mut taken = write(second, "second list");
        taken.extend(changes_below(&sandbox, "directory", |changes| {
            changes.remove_other_managed_files_in_directory(RemoveOtherManagedFiles {
                keep: vec!["theirs".to_string()],
                owners: vec!["first list".to_string(), "second list".to_string()],
            });
        }));
        run(&sandbox, taken).unwrap();
        assert_eq!(sandbox.run("grep -o '\"owner\".*' state/written.json"), "\"owner\": \"second list\"", "{first:?}");

        for directory in [first.0, second.0] {
            let changes = changes_below(&sandbox, directory, |changes| leave_the_second_list(changes, &[]));
            assert_eq!(run(&sandbox, changes).unwrap(), (vec![], vec![]), "{first:?}");
            assert_eq!(sandbox.run("cat directory/theirs"), "old", "{first:?}");
        }
    }
}

#[test]
fn a_symlink_to_the_directory_leads_to_the_same_file() {
    let sandbox = sandbox_with_a_file_of_the_second_list();
    sandbox.run("ln -s directory link");
    let before = sandbox.run(STATE);
    let through_the_link = || {
        changes_below(&sandbox, "link", |changes| {
            changes.write_managed_file_in_directory(managed("theirs", "old", "first list"));
            changes.leave_files_of("second list", HINT);
        })
    };

    let refusal = run(&sandbox, through_the_link()).expect_err("the file belongs to the second list");
    assert!(refusal.ends_with(&REFUSAL.replace("directory", "link")), "{refusal}");

    let mut forced = through_the_link();
    forced.push(Change::Force(true));
    let (shown, failures) = run(&sandbox, forced).unwrap();
    assert_eq!(shown, [LEFT.replace("directory", "link")]);
    assert_eq!(failures, [NOT_CHANGED.replace("directory", "link")]);
    assert_eq!(sandbox.run(STATE), before);

    let mut twice = changes_below(&sandbox, "link", |changes| {
        changes.write_managed_file_in_directory(managed("theirs", "new", "second list"));
    });
    twice.extend(changes_below(&sandbox, "directory", |changes| {
        changes.write_managed_file_in_directory(managed("theirs", "new", "second list"));
    }));
    let refusal = run(&sandbox, twice).expect_err("two changes write one file");
    assert!(refusal.ends_with("two changes name SANDBOX/directory/theirs"), "{refusal}");
    assert_eq!(sandbox.run(STATE), before);
}

#[test]
fn an_owner_without_a_name_is_refused() {
    let calls: [(&str, Fill); 4] = [
        ("writeManagedFile", |changes| {
            changes.write_managed_file_in_directory(managed("theirs", "old", ""));
        }),
        ("removeManagedFile", |changes| {
            changes.remove_managed_file_in_directory(removed("theirs", ""));
        }),
        ("removeOtherManagedFiles", |changes| {
            changes.remove_other_managed_files_in_directory(RemoveOtherManagedFiles {
                keep: vec![],
                owners: vec![String::new()],
            });
        }),
        ("leave_files_of", |changes| changes.leave_files_of("", HINT)),
    ];
    for (name, fill) in calls {
        let sandbox = sandbox_with_a_file_of_the_second_list();
        let before = sandbox.run(STATE);
        let refusal = run(&sandbox, changes_below(&sandbox, "directory", fill)).expect_err(name);
        assert!(refusal.ends_with("the name of an owner is empty"), "{name}: {refusal}");
        assert_eq!(sandbox.run(STATE), before, "{name}");
    }
}

#[test]
fn a_repository_that_would_miss_the_file_of_another_owner_is_refused_also_with_force() {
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
        for (is_named, is_forced) in [(true, false), (true, true), (false, false), (false, true)] {
            if name == "gitClone" && !is_named {
                continue;
            }

            let sandbox = sandbox_with_a_file_of_the_second_list();
            sandbox.run(given);
            let before = sandbox.run(STATE);

            let mut changes = changes_below(&sandbox, "", fill);
            changes.extend(changes_below(&sandbox, "directory", |changes| {
                if is_named {
                    leave_the_second_list(changes, &[]);
                }
                changes.force(is_forced);
            }));

            let reason = if is_named { REFUSAL } else { REFUSAL_WITHOUT_OWNER };
            let expected = if is_forced { format!("{reason}{A_REPOSITORY_NEEDS_THE_FILE}") } else { reason.to_string() };
            let refusal = run(&sandbox, changes.clone()).expect_err(name);
            assert!(refusal.ends_with(&expected), "{name}: {refusal}");
            assert_eq!(sandbox.run(STATE), before, "{name}");

            if !is_named {
                sandbox.run(REMOVE_THE_FILE_WITH_A_COMMIT);
                run(&sandbox, changes).expect("the repository no longer holds the file");
                assert_eq!(sandbox.run("ls directory"), "ours", "{name}");
            }
        }
    }
}

#[test]
fn a_file_removed_with_a_commit_is_a_conflict_while_the_other_branch_changes_it_and_git_solves_it() {
    let sandbox = sandbox_with_a_file_of_the_second_list();
    sandbox.run(
        "cd directory; git init --quiet --initial-branch main; git add .; git commit --quiet --message one
         git switch --quiet --create next; printf new > theirs; git commit --quiet --all --message two; git switch --quiet main
         git rm --quiet theirs; git commit --quiet --message three",
    );
    let reads = SampleReadsSystem::new(SampleSettings {
        directory: sandbox.path(""),
        program: "git".into(),
        signers_directory: sandbox.path(""),
    });
    let merge = || {
        reads.git_build_merge_in_directory(GitBuildMerge {
            path: "directory".to_string(),
            ours: "main".to_string(),
            theirs: "next".to_string(),
            message: "both".to_string(),
            sign: false,
        })
    };

    let refusal = sandbox.chain(&merge().expect_err("both branches change the file"));
    assert!(refusal.ends_with("the merge has a conflict in theirs"), "{refusal}");

    sandbox.run("cd directory; git merge --quiet next || git rm --quiet theirs; git commit --quiet --message solved");
    merge().unwrap_or_else(|error| panic!("{}", sandbox.chain(&error)));
    assert_eq!(sandbox.run("ls directory"), "");
}

#[test]
fn a_file_behind_a_symlink_stays_and_a_forced_run_performs_every_other_change() {
    let wishes: [(&str, Fill); 4] = [
        ("nobody names the owner", |changes| {
            changes.remove_other_managed_files_in_directory(only_the_first_list(&["ours"]));
        }),
        ("another owner wants the file", |changes| {
            changes.write_managed_file_in_directory(managed("deep/theirs", "new", "first list"));
        }),
        ("the owner writes the file", |changes| {
            changes.write_managed_file_in_directory(managed("deep/theirs", "new", "second list"));
        }),
        ("the owner drops the file", |changes| {
            changes.remove_managed_file_in_directory(removed("deep/theirs", "second list"));
        }),
    ];
    for (name, fill) in wishes {
        let sandbox = sandbox::Sandbox::new();
        let installed = changes_below(&sandbox, "directory", |changes| {
            changes.write_managed_file_in_directory(managed("deep/theirs", "old", "second list"));
        });
        run(&sandbox, installed).unwrap();
        sandbox.run("mv directory/deep elsewhere; ln -s ../elsewhere directory/deep");
        let changes = |is_forced: bool| {
            changes_below(&sandbox, "directory", |changes| {
                changes.write_managed_file_in_directory(managed("ours", "hello", "first list"));
                fill(changes);
                changes.force(is_forced);
            })
        };

        let refusal = run(&sandbox, changes(false)).expect_err(name);
        assert!(refusal.ends_with(BEHIND_A_SYMLINK), "{name}: {refusal}");
        assert_eq!(sandbox.run("ls directory"), "deep", "{name}");

        let (shown, failures) = run(&sandbox, changes(true)).expect(name);
        let left = format!("error: SANDBOX/directory/deep/theirs stays as it is, because it belongs to second list, and {BEHIND_A_SYMLINK}");
        assert_eq!(shown, [left.as_str(), "create managed SANDBOX/directory/ours: nothing becomes hello"], "{name}");
        assert_eq!(failures, ["SANDBOX/directory/deep/theirs was not changed"], "{name}");
        assert_eq!(sandbox.run("cat elsewhere/theirs directory/ours"), "oldhello", "{name}");
        assert_eq!(sandbox.run("grep -c 'second list' state/written.json"), "1", "{name}");
    }
}

#[test]
fn a_replaced_directory_stops_no_other_change_and_its_files_count_as_edited() {
    let sandbox = sandbox_with_a_file_of_the_second_list();
    let write = |directory: &str, path: &str, content: &str, owner: &str, is_forced: bool| {
        changes_below(&sandbox, directory, |changes| {
            changes.write_managed_file_in_directory(managed(path, content, owner));
            changes.force(is_forced);
        })
    };
    run(&sandbox, write("second", "kept", "hello", "first list", false)).unwrap();
    sandbox.run("mv directory moved; ln -s moved directory; rm -r second; printf file > second; mkdir third");

    let ours = || write("third", "ours", "hello", "first list", false);
    let (shown, failures) = run(&sandbox, ours()).unwrap();
    assert_eq!(shown, [REPLACED, "create managed SANDBOX/third/ours: nothing becomes hello"]);
    assert_eq!(failures, [""; 0]);
    assert_eq!(run(&sandbox, ours()).unwrap(), (vec![], vec![]));
    assert_eq!(sandbox.run("grep -c '\"owner\"' state/written.json"), "3");

    let refusal = run(&sandbox, write("directory", "theirs", "new", "second list", false)).expect_err("the file is edited");
    assert!(refusal.contains("SANDBOX/directory/theirs was edited after sample-tool wrote it"), "{refusal}");
    let (shown, _) = run(&sandbox, write("directory", "theirs", "new", "second list", true)).unwrap();
    assert_eq!(shown, ["change edited managed SANDBOX/directory/theirs: old becomes new"]);
    assert_eq!(sandbox.run("cat moved/theirs"), "new");

    run(&sandbox, write("second", "kept", "new", "first list", false)).expect_err("a file stands at the place of the directory");
    let (shown, failures) = run(&sandbox, write("second", "kept", "new", "first list", true)).unwrap();
    let left = "error: SANDBOX/second/kept stays as it is, because it belongs to first list, and ";
    assert!(shown.len() == 1 && shown[0].starts_with(left), "{shown:?}");
    assert_eq!(failures, ["SANDBOX/second/kept was not changed"]);
    assert_eq!(sandbox.run("cat second"), "file");
}

#[test]
fn a_directory_that_became_a_link_to_another_installed_directory_leaves_the_files_there_to_their_owner() {
    let sandbox = sandbox_with_a_file_of_the_second_list();
    let write = |changes: &mut SampleChanges| {
        changes.write_managed_file_in_directory(managed("theirs", "hello", "first list"));
    };
    run(&sandbox, changes_below(&sandbox, "other", write)).unwrap();
    sandbox.run("rm -r directory; ln -s other directory");

    assert_eq!(run(&sandbox, changes_below(&sandbox, "other", write)).unwrap(), (vec![REPLACED.to_string()], vec![]));
    assert_eq!(run(&sandbox, changes_below(&sandbox, "other", write)).unwrap(), (vec![], vec![]));
    assert_eq!(sandbox.run("grep -o '\"owner\".*' state/written.json"), "\"owner\": \"first list\"");
}

fn forced_run_of(sandbox: &sandbox::Sandbox, writer: Option<&str>, unchanged_owners: &[&str]) -> Vec<Change> {
    changes_below(sandbox, "directory", |changes| {
        if let Some(owner) = writer {
            changes.write_managed_file_in_directory(managed("theirs", "old", owner));
        }
        let every_owner = ["first list", "second list"];
        changes.remove_other_managed_files_in_directory(RemoveOtherManagedFiles {
            keep: writer.iter().map(|_| "theirs".to_string()).collect(),
            owners: every_owner.iter().filter(|owner| !unchanged_owners.contains(owner)).map(|owner| owner.to_string()).collect(),
        });
        for owner in unchanged_owners {
            changes.leave_files_of(*owner, HINT);
        }
        changes.force(true);
    })
}

#[test]
fn a_file_gets_another_owner_only_after_a_run_that_read_its_owner_without_the_file() {
    let nothing = (vec![], vec![]);
    let left = (vec![LEFT.to_string()], vec![NOT_CHANGED.to_string()]);
    let start = || {
        let sandbox = sandbox_with_a_file_of_the_second_list();
        let before = sandbox.run(STATE);
        let changes = forced_run_of(&sandbox, Some("first list"), &["second list"]);
        assert_eq!(run(&sandbox, changes).unwrap(), left);
        assert_eq!(sandbox.run(STATE), before);
        (sandbox, before)
    };

    let (still_broken, before) = start();
    let changes = forced_run_of(&still_broken, None, &["second list"]);
    assert_eq!(run(&still_broken, changes).unwrap(), nothing);
    assert_eq!(still_broken.run(STATE), before);

    let (repaired, before) = start();
    for unchanged_owners in [vec![], vec!["first list"], vec!["second list"]] {
        let writer = (!unchanged_owners.contains(&"second list")).then_some("second list");
        let changes = forced_run_of(&repaired, writer, &unchanged_owners);
        assert_eq!(run(&repaired, changes).unwrap(), nothing, "{unchanged_owners:?}");
        assert_eq!(repaired.run(STATE), before, "{unchanged_owners:?}");
    }

    let (repaired_without_the_file, _) = start();
    let changes = forced_run_of(&repaired_without_the_file, Some("first list"), &[]);
    assert_eq!(run(&repaired_without_the_file, changes).unwrap(), nothing);
    assert_eq!(repaired_without_the_file.run("grep -o '\"owner\".*' state/written.json"), "\"owner\": \"first list\"");
    let changes = forced_run_of(&repaired_without_the_file, None, &[]);
    let (shown, _) = run(&repaired_without_the_file, changes).unwrap();
    assert_eq!(shown, ["remove unused SANDBOX/directory/theirs: old becomes nothing"]);
    assert_eq!(repaired_without_the_file.run("ls directory"), "");
}

#[test]
fn an_installed_file_of_an_owner_that_nobody_named_stays_and_only_a_forced_run_performs_the_other_changes() {
    for content in ["old", "new"] {
        for (wants_the_file, names_the_owners) in [(true, true), (true, false), (false, true)] {
            let sandbox = sandbox_with_a_file_of_the_second_list();
            let before = sandbox.run(THEIRS);
            let changes = |is_forced: bool| {
                changes_below(&sandbox, "directory", |changes| {
                    changes.write_managed_file_in_directory(managed("ours", "hello", "first list"));
                    if wants_the_file {
                        changes.write_managed_file_in_directory(managed("theirs", content, "first list"));
                    }
                    if names_the_owners {
                        let keep: &[&str] = if wants_the_file { &["ours", "theirs"] } else { &["ours"] };
                        changes.remove_other_managed_files_in_directory(only_the_first_list(keep));
                    }
                    changes.force(is_forced);
                })
            };

            let refusal = run(&sandbox, changes(false)).expect_err("nobody named the owner of the file");
            assert!(refusal.ends_with(WITHOUT_OWNER), "{refusal}");
            assert_eq!(sandbox.run(THEIRS), before);
            assert_eq!(sandbox.run("ls directory"), "theirs");

            let (shown, failures) = run(&sandbox, changes(true)).unwrap();
            assert_eq!(shown, [LEFT_WITHOUT_OWNER,"create managed SANDBOX/directory/ours: nothing becomes hello"]);
            assert_eq!(failures, [NOT_CHANGED]);
            assert_eq!(sandbox.run(THEIRS), before);
            assert_eq!(sandbox.run("cat directory/ours"), "hello");

            sandbox.run("rm directory/theirs");
            run(&sandbox, changes(false)).unwrap();
            let expected = if wants_the_file { content } else { "missing" };
            assert_eq!(sandbox.run("cat directory/theirs 2> /dev/null || echo missing"), expected);
            assert_eq!(sandbox.run("grep -c 'second list' state/written.json || true"), "0");
        }
    }
}

#[test]
fn the_order_of_the_calls_decides_nothing() {
    for first in 0..4 {
        let sandbox = sandbox_with_a_file_of_the_second_list();
        let before = sandbox.run(STATE);
        let mut changes = changes_below(&sandbox, "directory", |changes| {
            changes.write_managed_file_in_directory(managed("theirs", "new", "first list"));
            changes.leave_files_of("second list", HINT);
            changes.remove_other_managed_files_in_directory(only_the_first_list(&["theirs"]));
            changes.force(true);
        });
        changes.rotate_left(first);

        let (shown, failures) = run(&sandbox, changes).unwrap();
        assert_eq!(shown, [LEFT], "{first}");
        assert_eq!(failures, [NOT_CHANGED], "{first}");
        assert_eq!(sandbox.run(STATE), before, "{first}");
    }
}

#[test]
fn an_owner_whose_files_stay_and_may_be_removed_in_one_run_is_refused() {
    for is_forced in [false, true] {
        for first in 0..3 {
            let sandbox = sandbox_with_a_file_of_the_second_list();
            let before = sandbox.run(STATE);
            let mut changes = changes_below(&sandbox, "directory", |changes| {
                changes.leave_files_of("first list", HINT);
                changes.remove_other_managed_files_in_directory(only_the_first_list(&[]));
                changes.force(is_forced);
            });
            changes.rotate_left(first);

            let refusal = run(&sandbox, changes).expect_err("the two calls say the opposite");
            let expected = "the program leaves the files of first list and also names first list as an owner whose files it may remove";
            assert!(refusal.ends_with(expected), "{refusal}");
            assert_eq!(sandbox.run(STATE), before);
        }
    }
}

#[test]
fn an_owner_whose_files_stay_needs_a_hint() {
    let sandbox = sandbox::Sandbox::new();
    let changes = changes_below(&sandbox, "directory", |changes| changes.leave_files_of("second list", ""));
    let refusal = run(&sandbox, changes).expect_err("the hint is empty");
    assert!(refusal.ends_with("the hint for the files of second list is empty"), "{refusal}");
}

#[test]
fn a_run_that_only_writes_files_removes_no_old_file_of_the_same_owner() {
    let sandbox = sandbox_with_a_file_of_the_second_list();
    for path in ["old", "ours"] {
        let changes = changes_below(&sandbox, "directory", |changes| {
            changes.write_managed_file_in_directory(managed(path, "hello", "first list"));
            changes.leave_files_of("second list", HINT);
        });
        let (shown, failures) = run(&sandbox, changes).unwrap();
        assert_eq!(shown, [format!("create managed SANDBOX/directory/{path}: nothing becomes hello")]);
        assert!(failures.is_empty(), "{failures:?}");
    }
    assert_eq!(sandbox.run("ls directory"), "old\nours\ntheirs");
    assert_eq!(sandbox.run("grep -c checksum state/written.json"), "3");
}

#[test]
fn an_edited_and_a_missing_file_of_an_unchanged_owner_keep_their_state() {
    let sandbox = sandbox::Sandbox::new();
    let changes = changes_below(&sandbox, "directory", |changes| {
        changes.write_managed_file_in_directory(managed("old", "hello", "first list"));
        for path in ["edited", "missing", "theirs"] {
            changes.write_managed_file_in_directory(managed(path, "hello", "second list"));
        }
    });
    run(&sandbox, changes).unwrap();
    sandbox.run("printf edited > directory/edited; rm directory/missing");

    let changes = changes_below(&sandbox, "directory", |changes| leave_the_second_list(changes, &[]));
    let (shown, failures) = run(&sandbox, changes).unwrap();

    assert_eq!(shown, ["remove unused SANDBOX/directory/old: hello becomes nothing"]);
    assert!(failures.is_empty(), "{failures:?}");
    assert_eq!(sandbox.run("cd directory && grep . *"), "edited:edited\ntheirs:hello");
    assert_eq!(sandbox.run("grep -c 'second list' state/written.json"), "3");
}

fn nothing_is_wanted(sandbox: &sandbox::Sandbox) -> Vec<Change> {
    changes_below(sandbox, "", |changes| {
        changes.remove_other_managed_files_in_directory(only_the_first_list(&[]));
    })
}

#[test]
fn a_run_that_removes_the_last_installed_file_removes_the_state_too() {
    for (given, left) in [
        ("true", "missing"),
        ("printf mine > state/notes", "state state/lock state/notes"),
        ("printf mine > state/shell/notes", "state state/lock state/shell state/shell/notes"),
    ] {
        let sandbox = sandbox::Sandbox::new();
        let changes = changes_below(&sandbox, "", |changes| {
            changes.write_managed_file_in_directory(managed("state/shell/code", "hello", "first list"));
            changes.write_managed_file_in_directory(managed("directory/file", "hello", "first list"));
        });
        run(&sandbox, changes).unwrap();
        sandbox.run(given);

        let (shown, _) = run(&sandbox, nothing_is_wanted(&sandbox)).unwrap();

        assert_eq!(shown.len(), 2, "{shown:?}");
        assert_eq!(sandbox.run(CONTENT_OF_THE_STATE), left, "{given}");
    }
}

#[test]
fn a_program_that_removed_its_state_can_change_files_again() {
    let sandbox = sandbox::Sandbox::new();
    let system = RunSystem::new(sandbox.path("state"));
    let written = |name: &str| {
        changes_below(&sandbox, "", |changes| {
            changes.write_managed_file_in_directory(managed(name, "hello", "first list"));
        })
    };

    for changes in [written("directory/one"), nothing_is_wanted(&sandbox), written("directory/two")] {
        let result = system.check(changes).and_then(|checked| checked.perform());
        result.map_err(|error| sandbox.chain(&error)).unwrap();
    }

    assert_eq!(sandbox.run("ls directory state"), "directory:\ntwo\n\nstate:\nlock\nwritten.json");
}

#[test]
fn a_file_of_an_unchanged_owner_keeps_its_owner_when_another_owner_wants_the_same_content_and_then_drops_the_file() {
    let same_content: [(&str, &str, Fill); 4] = [
        ("", "edited", |changes| {
            changes.write_managed_file_in_directory(managed("directory/theirs", "new", "first list"));
        }),
        ("directory", "old", |changes| {
            changes.write_managed_file_in_directory(managed("theirs", "old", "first list"));
        }),
        ("directory", "edited", |changes| {
            changes.write_managed_file_in_directory(managed("theirs", "old", "first list"));
        }),
        ("", "old", |changes| {
            changes.write_managed_file_in_directory(managed("directory/theirs", "old", "first list"));
        }),
    ];

    for (directory, content, fill) in same_content {
        let sandbox = sandbox_with_a_file_of_the_second_list();
        sandbox.run(&format!("printf {content} > directory/theirs"));
        let before = sandbox.run(STATE);

        let mut wanted = changes_below(&sandbox, directory, fill);
        wanted.extend(only_the_first_list_changes(&sandbox));

        let refusal = run(&sandbox, wanted.clone()).expect_err("a new owner counts as a change");
        assert!(refusal.ends_with(REFUSAL), "{refusal}");
        assert_eq!(sandbox.run(STATE), before);

        wanted.push(Change::Force(true));
        let (shown, failures) = run(&sandbox, wanted).unwrap();
        assert_eq!(shown, [LEFT]);
        assert_eq!(failures, [NOT_CHANGED]);
        assert_eq!(sandbox.run(STATE), before);

        let mut dropped = changes_below(&sandbox, directory, |changes| leave_the_second_list(changes, &[]));
        dropped.push(Change::Force(true));
        assert_eq!(run(&sandbox, dropped).unwrap(), (vec![], vec![]));
        assert_eq!(sandbox.run(STATE), before);
    }
}
