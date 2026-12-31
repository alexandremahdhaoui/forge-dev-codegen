#![allow(clippy::pedantic)]
#[allow(dead_code)]
#[path = "support/sandbox.rs"]
mod sandbox;

use sample_crate::{read_program_output, run_program};

const A_REPOSITORY_THAT_READS_THE_INSTALLED_SETTINGS: &str = r#"
    git init --quiet --bare --initial-branch main remote
    git init --quiet --bare --initial-branch main second
    git clone --quiet remote repository 2> /dev/null
    git -C repository commit --quiet --allow-empty --message one
    git -C repository push --quiet
    git -C repository config include.path "$PWD/.gitconfig""#;
const A_REPOSITORY_WITH_A_TAG_AND_A_SUBMODULE: &str = "
    git init --quiet --bare --initial-branch main remote
    git -C remote config receive.advertisePushOptions true
    printf '#!/bin/sh\necho ${GIT_PUSH_OPTION_0-none} > options\n' > remote/hooks/pre-receive
    chmod +x remote/hooks/pre-receive
    git init --quiet --bare --initial-branch main inner
    git clone --quiet inner seed 2> /dev/null
    git -C seed commit --quiet --allow-empty --message one
    git -C seed push --quiet
    git clone --quiet remote repository 2> /dev/null
    cd repository
    git -c protocol.file.allow=always submodule --quiet add ../inner submodule
    git -C submodule commit --quiet --allow-empty --message hidden
    git add --all
    git commit --quiet --message one
    git tag --annotate --message hidden hidden
    mkdir -p .git/hooks
    printf '#!/bin/sh\necho started > hook\n' > .git/hooks/pre-push
    chmod +x .git/hooks/pre-push";

#[test]
fn a_push_sends_only_its_branch_with_every_setting_of_the_user() {
    use sample_crate::everything::adapter::run_system::RunSystem;
    use sample_crate::everything::port::run::Run;
    use sample_crate::everything::types::run::GitPush;
    use sample_crate::everything::types::sample_ports::{SampleChanges, SampleSettings};
    for setting in ["push.followTags true", "push.recurseSubmodules on-demand", "push.pushOption hidden"] {
        let sandbox = sandbox::Sandbox::new();
        sandbox.run(A_REPOSITORY_WITH_A_TAG_AND_A_SUBMODULE);
        sandbox.run(&format!("git -C repository config {setting}"));
        let mut changes = SampleChanges::new(&SampleSettings {
            directory: sandbox.path(""),
            program: "git".into(),
            signers_directory: sandbox.path(""),
        });
        changes.git_push_in_directory(GitPush {
            path: "repository".to_string(),
            commit: sandbox.run("git -C repository rev-parse HEAD"),
            address: sandbox.text("SANDBOX/remote"),
            branch: "main".to_string(),
        });

        let checked = RunSystem::new(sandbox.path("state")).check(changes.into_list());
        let checked = checked.unwrap_or_else(|error| panic!("{}", sandbox.chain(&error)));
        checked.perform().unwrap_or_else(|error| panic!("{}", sandbox.chain(&error)));

        assert_eq!(sandbox.run("git -C remote for-each-ref --format='%(refname)'"), "refs/heads/main", "{setting}");
        assert_eq!(sandbox.run("git -C inner log --format=%s main"), "one", "{setting}");
        assert_eq!(sandbox.run("cat remote/options"), "none", "{setting}");
        assert_eq!(sandbox.run("cat repository/hook"), "started", "{setting}");
    }
}

#[test]
fn a_run_that_installs_another_address_in_the_settings_of_git_sends_nothing_and_the_next_run_shows_the_new_address() {
    use sample_crate::everything::adapter::run_system::RunSystem;
    use sample_crate::everything::adapter::sample_reads_system::SampleReadsSystem;
    use sample_crate::everything::port::run::Run;
    use sample_crate::everything::port::sample_reads::SampleReads;
    use sample_crate::everything::types::run::{GitFetch, GitPush, WriteManagedFile};
    use sample_crate::everything::types::sample_ports::{SampleChanges, SampleSettings};
    for (name, address, base, replaced, real) in [
        ("another server", "SANDBOX/remote", "SANDBOX/second", "SANDBOX/remote", "SANDBOX/second"),
        ("ssh on a new computer", "file://SANDBOX/remote", "SANDBOX/", "file://SANDBOX/", "SANDBOX/remote"),
    ] {
        let sandbox = sandbox::Sandbox::new();
        sandbox.run(A_REPOSITORY_THAT_READS_THE_INSTALLED_SETTINGS);
        let settings = SampleSettings {
            directory: sandbox.path(""),
            program: "git".into(),
            signers_directory: sandbox.path(""),
        };
        let fetch = || {
            let request = GitFetch {
                path: "repository".to_string(),
                address: sandbox.text(address),
                branch: "main".to_string(),
                allowed_signers: None,
            };
            let fetched = SampleReadsSystem::new(settings.clone()).git_fetch_in_directory(request);
            fetched.unwrap_or_else(|error| panic!("{name}: {}", sandbox.chain(&error)));
        };
        let run = |content: Option<String>| {
            let mut changes = SampleChanges::new(&settings);
            if let Some(content) = content {
                changes.write_managed_file_in_directory(WriteManagedFile {
                    path: ".gitconfig".to_string(),
                    mode: 0o644,
                    content: content.into_bytes(),
                    owner: "setup".to_string(),
                });
            }
            changes.git_push_in_directory(GitPush {
                path: "repository".to_string(),
                commit: sandbox.run("git -C repository rev-parse HEAD"),
                address: sandbox.text(address),
                branch: "main".to_string(),
            });
            let checked = RunSystem::new(sandbox.path("state")).check(changes.into_list());
            let checked = checked.unwrap_or_else(|error| panic!("{name}: {}", sandbox.chain(&error)));
            let shown = checked.show().pop().expect("the push has a line");
            (sandbox.hidden(&shown.target), checked.perform().map_err(|error| sandbox.chain(&error)))
        };

        fetch();
        sandbox.run("git -C repository commit --quiet --allow-empty --message two");
        let installed = sandbox.text(&format!("[url \"{base}\"]\n\tinsteadOf = {replaced}\n"));
        let (shown, result) = run(Some(installed.clone()));
        assert_eq!(shown, format!("1 commit of repository, branch main to {address}"), "{name}");
        let refusal = result.expect_err(name);
        let expected = format!("nothing was sent, because this run installed new settings of git, and git now pushes to {real} and no longer to {address}");
        assert!(refusal.ends_with(&expected), "{name}: {refusal}");
        assert_eq!(sandbox.run("git -C remote log --format=%s main; git -C second for-each-ref"), "one", "{name}");
        assert_eq!(sandbox.run("cat .gitconfig"), installed.trim_end(), "{name}");
        assert_eq!(sandbox.run("git -C repository log --format=%s"), "two\none", "{name}");

        fetch();
        let (shown, result) = run(None);
        assert!(shown.ends_with(&format!(" of repository, branch main to {real}")), "{name}: {shown}");
        result.unwrap_or_else(|error| panic!("{name}: {error}"));
        assert_eq!(sandbox.run(&sandbox.text(&format!("git -C {real} log --format=%s main"))), "two\none", "{name}");
    }
}

#[test]
fn two_pushes_of_one_run_keep_their_own_addresses_and_only_the_push_with_a_new_address_sends_nothing() {
    use sample_crate::everything::adapter::run_system::RunSystem;
    use sample_crate::everything::adapter::sample_reads_system::SampleReadsSystem;
    use sample_crate::everything::port::run::Run;
    use sample_crate::everything::port::sample_reads::SampleReads;
    use sample_crate::everything::types::run::{GitFetch, GitPush, WriteManagedFile};
    use sample_crate::everything::types::sample_ports::{SampleChanges, SampleSettings};
    for addresses in [["SANDBOX/remote", "SANDBOX/second"], ["SANDBOX/second", "SANDBOX/remote"]] {
        let sandbox = sandbox::Sandbox::new();
        sandbox.run(A_REPOSITORY_THAT_READS_THE_INSTALLED_SETTINGS);
        sandbox.run("git init --quiet --bare --initial-branch main third");
        let settings = SampleSettings {
            directory: sandbox.path(""),
            program: "git".into(),
            signers_directory: sandbox.path(""),
        };
        let request = GitFetch {
            path: "repository".to_string(),
            address: sandbox.text("SANDBOX/remote"),
            branch: "main".to_string(),
            allowed_signers: None,
        };
        let fetched = SampleReadsSystem::new(settings.clone()).git_fetch_in_directory(request);
        fetched.unwrap_or_else(|error| panic!("{}", sandbox.chain(&error)));
        sandbox.run("git -C repository commit --quiet --allow-empty --message two");

        let mut changes = SampleChanges::new(&settings);
        changes.write_managed_file_in_directory(WriteManagedFile {
            path: ".gitconfig".to_string(),
            mode: 0o644,
            content: sandbox.text("[url \"SANDBOX/third\"]\n\tinsteadOf = SANDBOX/second\n").into_bytes(),
            owner: "setup".to_string(),
        });
        for address in addresses {
            changes.git_push_in_directory(GitPush {
                path: "repository".to_string(),
                commit: sandbox.run("git -C repository rev-parse HEAD"),
                address: sandbox.text(address),
                branch: "main".to_string(),
            });
        }
        let checked = RunSystem::new(sandbox.path("state")).check(changes.into_list());
        let checked = checked.unwrap_or_else(|error| panic!("{}", sandbox.chain(&error)));
        let refusal = sandbox.chain(&checked.perform().expect_err(addresses[0]));

        assert!(
            refusal.ends_with("git now pushes to SANDBOX/third and no longer to SANDBOX/second"),
            "{refusal}"
        );
        assert_eq!(sandbox.run("git -C remote log --format=%s main"), "two\none", "{addresses:?}");
        assert_eq!(sandbox.run("git -C second for-each-ref; git -C third for-each-ref"), "", "{addresses:?}");
    }
}

#[test]
fn a_signal_without_a_name_is_shown_with_its_number_only() {
    use read_program_output::port::sample_reads::SampleReads;
    let sandbox = sandbox::Sandbox::new();
    sandbox.run(r"printf '#!/bin/sh\nkill -34 $$\n' > program && chmod +x program");
    let settings = read_program_output::types::sample_ports::SampleSettings {
        program: sandbox.path("program"),
    };
    let reads = read_program_output::adapter::sample_reads_system::SampleReadsSystem::new(settings);
    let error = reads
        .read_output_of_program(read_program_output::types::run::ReadProgramOutput {
            arguments: vec![],
            environment: vec![],
        })
        .expect_err("the program ended well");
    let text = sandbox.chain(&error);
    assert!(text.ends_with("/program ended with signal: 34"), "{text}");
}

const EVERY_FILE: &str = "cd repository && find . -name .git -prune -o -type f -print | cut -c 3- | LC_ALL=C sort";
const FILES_OF_A_REPOSITORY: &str = r"
    cd repository
    printf '*.key\nbuild/\n' > .gitignore
    mkdir -p files/dots/.d build
    printf one > files/dots/.d/tracked
    git add .
    git commit --quiet --message one
    git init --quiet --initial-branch main files/dots/.d
    printf one > files/dots/.d/new
    printf one > files/dots/.d/new.key
    printf one > build/file
    printf one > file
    printf one > .file.sample-tool-1798069249955111041";

#[test]
fn every_file_of_a_repository_is_either_in_the_commit_or_in_the_list_of_the_files_that_git_leaves_out() {
    use sample_crate::everything::port::sample_reads::SampleReads;
    use sample_crate::everything::types::run::{CommitContent, GitBuildCommit, GitReadSkippedFiles};
    let sandbox = sandbox::Sandbox::new();
    sandbox.run("git init --quiet --initial-branch main repository");
    sandbox.run(FILES_OF_A_REPOSITORY);

    let reads = sample_crate::everything::adapter::sample_reads_system::SampleReadsSystem::new(
        sample_crate::everything::types::sample_ports::SampleSettings {
            directory: sandbox.path(""),
            program: "git".into(),
            signers_directory: sandbox.path(""),
        },
    );
    let left = reads
        .git_read_skipped_files_in_directory(GitReadSkippedFiles { path: "repository".to_string() })
        .unwrap_or_else(|error| panic!("{}", sandbox.chain(&error)))
        .expect("the directory is a repository");
    let built = reads
        .git_build_commit_in_directory(GitBuildCommit {
            path: "repository".to_string(),
            parent: "HEAD".to_string(),
            content: CommitContent::WorkingDirectory,
            message: "two".to_string(),
            sign: false,
        })
        .unwrap_or_else(|error| panic!("{}", sandbox.chain(&error)));

    assert_eq!(left, [".file.sample-tool-1798069249955111041", "build/file", "files/dots/.d/new.key"]);
    let mut files: Vec<String> = built.files.into_keys().chain(left).collect();
    files.sort();
    assert_eq!(files.join("\n"), sandbox.run(EVERY_FILE));
}

#[test]
fn the_program_that_starts_is_the_program_that_the_check_found_in_the_path_of_the_caller() {
    for program in ["uname", "only-for-the-caller"] {
        let sandbox = sandbox::Sandbox::new();
        sandbox.run("mkdir directory");
        sandbox.run(&format!(
            r#"printf '#!/bin/sh\necho caller > "${{0%%/*}}/said"\necho caller\n' > directory/{program}"#
        ));
        sandbox.run(&format!("chmod +x directory/{program}"));
        let directory = sandbox.path("directory").display().to_string();

        {
            use read_program_output::port::sample_reads::SampleReads;
            use read_program_output::types::run::{ReadProgramOutput, Variable};
            let settings = read_program_output::types::sample_ports::SampleSettings { program: program.into() };
            let reads = read_program_output::adapter::sample_reads_system::SampleReadsSystem::new(settings);
            let answer = reads
                .read_output_of_program(ReadProgramOutput {
                    arguments: vec![],
                    environment: vec![Variable { name: "PATH".to_string(), value: directory.clone() }],
                })
                .unwrap_or_else(|error| panic!("{program}: {}", sandbox.chain(&error)));
            assert_eq!(sandbox::read(answer.stdout), "caller\n", "{program}");
        }

        sandbox.run("rm -f directory/said");

        {
            use run_program::port::run::Run;
            use run_program::types::run::{RunProgram, Variable};
            let settings = run_program::types::sample_ports::SampleSettings { program: program.into() };
            let mut changes = run_program::types::sample_ports::SampleChanges::new(&settings);
            changes.run_program_program(RunProgram {
                arguments: vec![],
                environment: vec![Variable { name: "PATH".to_string(), value: directory }],
            });
            let run = run_program::adapter::run_system::RunSystem::new(sandbox.path("state"));
            run.check(changes.into_list())
                .and_then(|checked| checked.perform())
                .unwrap_or_else(|error| panic!("{program}: {}", sandbox.chain(&error)));
        }

        assert_eq!(sandbox.run("cat directory/said 2> /dev/null || echo never"), "caller", "{program}");
    }
}
