#![allow(clippy::pedantic)]
#[allow(dead_code)]
#[path = "support/sandbox.rs"]
mod sandbox;

use sample_crate::{read_program_output, run_program};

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
