{{ .Header }}

use std::path::Path;

use {{ .CratePath }}adapter::run_programs::{self, Programs};
use {{ .CratePath }}port::failure::Cause;

const NO_TABLE: &[u8] = b"no crontab for ";

pub fn read_table(programs: &Programs, program: &Path) -> Result<Vec<u8>, Cause> {
    run_programs::refuse_a_missing_program(program, None)?;
    let command = run_programs::in_its_own_group(programs.command(program, &["-l"])?);
    let output = run_programs::finish(command)?;
    if output.status.success() {
        return Ok(output.stdout);
    }
    if output.stderr.starts_with(NO_TABLE) {
        return Ok(Vec::new());
    }
    Err(run_programs::refusal(&program.display().to_string(), &output).during("reading the cron table"))
}
