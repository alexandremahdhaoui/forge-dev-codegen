{{- define "system" -}}
{{ .Header }}

use std::ffi::OsStr;

use {{ .CratePath }}adapter::run_names::{quoted, quoted_path};
use {{ .CratePath }}adapter::run_programs::{refuse_a_missing_program, Programs};
use {{ .CratePath }}adapter::run_system::{Checked, Impossible};
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{RunProgramChange, ShownChange};

impl Impossible for RunProgramChange {
    fn check(&self, _programs: &Programs) -> Result<Option<Checked>, Cause> {
        let mut variables = self.request.environment.iter().rev();
        let directories = variables.find(|variable| variable.name == "PATH");
        refuse_a_missing_program(&self.program, directories.map(|variable| OsStr::new(&variable.value)))?;
        let mut words = vec![quoted_path(&self.program)];
        words.extend(self.request.arguments.iter().map(|argument| quoted(argument)));
        let mut target = words.join(" ");
        if !self.request.environment.is_empty() {
            let names: Vec<String> = self.request.environment.iter().map(|variable| quoted(&variable.name)).collect();
            target += &format!(", with the variables {}", names.join(", "));
        }
        Ok(Some(Checked {
            shown: ShownChange::without_content("start", target),
            address: String::new(),
        }))
    }

    fn send(&self, programs: &Programs, _checked: &Checked) -> Result<(), Cause> {
        @step "start {}", self.program.display()
        let mut command = programs.command(&self.program, &self.request.arguments)?;
        command.envs(self.request.environment.iter().map(|variable| (&variable.name, &variable.value)));
        let status = command
            .stdout(programs.visible_output())
            .status()
            .map_err(|error| Cause::of(format!("starting {}", self.program.display()), error))?;
        if status.success() {
            return Ok(());
        }
        Err(Cause::new(format!("{} ended with {status}", self.program.display())))
    }
}
{{ end -}}
