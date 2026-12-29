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
