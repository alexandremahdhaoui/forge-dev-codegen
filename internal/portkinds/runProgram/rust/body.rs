{{- define "system" -}}
{{ .Header }}

use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}adapter::run_system::Impossible;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{RunProgramChange, ShownChange};

impl Impossible for RunProgramChange {
    fn show(&self) -> ShownChange {
        let mut words = vec![self.program.display().to_string()];
        words.extend(self.request.arguments.iter().cloned());
        let mut target = words.join(" ");
        if !self.request.environment.is_empty() {
            let names: Vec<&str> = self.request.environment.iter().map(|variable| variable.name.as_str()).collect();
            target += &format!(" with the variables {}", names.join(", "));
        }
        ShownChange {
            action: "start".to_string(),
            target,
            before: None,
            after: None,
        }
    }

    fn send(&self, programs: &Programs) -> Result<(), Cause> {
        @step "start {}", self.program.display()
        let mut command = programs.command(&self.program, &self.request.arguments)?;
        command.envs(self.request.environment.iter().map(|variable| (&variable.name, &variable.value)));
        let status = command
            .status()
            .map_err(|error| Cause::of(format!("starting {}", self.program.display()), error))?;
        if status.success() {
            return Ok(());
        }
        Err(Cause::new(format!("{} ended with {status}", self.program.display())))
    }
}
{{ end -}}
