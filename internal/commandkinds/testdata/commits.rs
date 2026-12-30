#![allow(clippy::pedantic)]
#[allow(dead_code)]
#[path = "support/sandbox.rs"]
mod sandbox;

use sample_crate::git_build_commit::adapter::sample_reads_system::SampleReadsSystem;
use sample_crate::git_build_commit::port::sample_reads::SampleReads;
use sample_crate::git_build_commit::types::run::{CommitContent, GitBuildCommit};
use sample_crate::git_build_commit::types::sample_ports::SampleSettings;
use sample_crate::git_move_branch::adapter::run_system::RunSystem;
use sample_crate::git_move_branch::port::run::Run;
use sample_crate::git_move_branch::types::run::GitMoveBranch;
use sample_crate::git_move_branch::types::sample_ports::{self as move_branch, SampleChanges};

#[test]
fn one_clone_with_two_paths_is_refused_and_two_worktrees_of_one_clone_move_together() {
    let sandbox = sandbox::Sandbox::new();
    sandbox.run("git init --quiet --initial-branch main repository");
    sandbox.run("git -C repository commit --quiet --allow-empty --message one");
    sandbox.run("git -C repository worktree add --quiet -b next ../next");
    sandbox.run("git -C next commit --quiet --allow-empty --message two");
    sandbox.run("git -C repository worktree add --quiet -b third ../third");
    sandbox.run("ln -s repository second");
    let check = |second: &str| {
        let mut changes = SampleChanges::new(&move_branch::SampleSettings {
            directory: sandbox.path(""),
            program: "git".into(),
        });
        for path in ["repository", second] {
            changes.git_move_branch_in_directory(GitMoveBranch {
                path: path.to_string(),
                from: "HEAD".to_string(),
                to: "next".to_string(),
                message: "move".to_string(),
            });
        }
        let checked = RunSystem::new(sandbox.path("state")).check(changes.into_list());
        checked.map(|_| ()).map_err(|error| sandbox.chain(&error))
    };

    let refusal = "refusing the changes: repository and second are the same clone, and a run moves a branch only once";
    assert_eq!(check("second"), Err(refusal.to_string()));
    assert_eq!(check("third"), Ok(()));
}

#[test]
fn commits_that_are_built_at_the_same_time_never_meet_in_one_index() {
    let sandbox = sandbox::Sandbox::new();
    sandbox.run("git init --quiet --initial-branch main repository");
    sandbox.run("printf one > repository/file");
    sandbox.run("git -C repository add .");
    sandbox.run("git -C repository commit --quiet --message one");
    sandbox.run("printf two > repository/file");
    let build = || {
        let reads = SampleReadsSystem::new(SampleSettings {
            directory: sandbox.path(""),
            program: "git".into(),
        });
        let built = reads
            .git_build_commit_in_directory(GitBuildCommit {
                path: "repository".to_string(),
                parent: "HEAD".to_string(),
                content: CommitContent::WorkingDirectory,
                message: "two".to_string(),
                sign: false,
            })
            .map_err(|error| sandbox.chain(&error))?;
        Ok(sandbox::read(built.files["file"].content.clone()))
    };

    let answers: Vec<Result<String, String>> = std::thread::scope(|scope| {
        let calls: Vec<_> = (0..16).map(|_| scope.spawn(build)).collect();
        calls.into_iter().map(|call| call.join().expect("waiting for a commit")).collect()
    });

    assert_eq!(answers, vec![Ok("two".to_string()); 16]);
    assert_eq!(sandbox.run("ls repository/.git | grep index"), "index");
}
