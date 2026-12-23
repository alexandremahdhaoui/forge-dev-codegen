{{ .Header }}

use std::ffi::OsStr;
use std::fs::File;
use std::os::unix::process::CommandExt;
use std::path::Path;
use std::process::{Command, Output, Stdio};

use {{ .CratePath }}port::failure::Cause;

#[derive(Default)]
pub struct Programs {
    lock: Option<File>,
}

impl Programs {
    pub fn that_hold(lock: File) -> Self {
        Self { lock: Some(lock) }
    }

    pub fn command<S: AsRef<OsStr>>(&self, program: &Path, arguments: &[S]) -> Result<Command, Cause> {
        let mut command = Command::new(program);
        command.args(arguments);
        match &self.lock {
            Some(lock) => command.stdin(lock.try_clone().map_err(|error| Cause::of("sharing the lock", error))?),
            None => command.stdin(Stdio::null()),
        };
        Ok(command)
    }
}

pub fn in_its_own_group(mut command: Command) -> Command {
    command.process_group(0);
    command
}

pub fn finish(mut command: Command) -> Result<Output, Cause> {
    command
        .output()
        .map_err(|error| Cause::of(format!("starting {}", command.get_program().display()), error))
}

pub fn answer(command: Command) -> Result<Vec<u8>, Cause> {
    let program = command.get_program().display().to_string();
    let output = finish(command)?;
    if output.status.success() {
        return Ok(output.stdout);
    }
    Err(refusal(&program, &output))
}

pub fn refusal(program: &str, output: &Output) -> Cause {
    let message = String::from_utf8_lossy(&output.stderr).trim().to_string();
    Cause::new(message).during(format!("{program} ended with {}", output.status))
}
