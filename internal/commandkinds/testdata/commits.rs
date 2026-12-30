#![allow(clippy::pedantic)]
#[allow(dead_code)]
#[path = "support/sandbox.rs"]
mod sandbox;

use sample_crate::git_build_commit::adapter::sample_reads_system::SampleReadsSystem;
use sample_crate::git_build_commit::port::sample_reads::SampleReads;
use sample_crate::git_build_commit::types::run::{CommitContent, GitBuildCommit};
use sample_crate::git_build_commit::types::sample_ports::SampleSettings;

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
