{{- define "system" -}}
{{ .Header }}

use {{ .CratePath }}adapter::run_files::{self, Place};
use {{ .CratePath }}adapter::run_git;
use {{ .CratePath }}adapter::run_journal::Keep;
use {{ .CratePath }}adapter::run_names::{quoted, quoted_path};
use {{ .CratePath }}adapter::run_programs::{self, Programs};
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{GitCloneChange, ShownChange};
use {{ .CratePath }}util::addresses::without_a_secret_path;

impl Keep for GitCloneChange {
    fn place(&self) -> Result<Place, Cause> {
        let place = Place::new(&self.directory, &self.request.path)?;
        run_git::refuse_a_bad_address(&self.request.address, &place.path())?;
        run_programs::refuse_a_missing_program(&self.program, None)?;
        Ok(place)
    }

    fn show(&self) -> ShownChange {
        let path = self.directory.join(&self.request.path);
        let address = without_a_secret_path(&self.request.address);
        let target = format!("{}: {}", quoted_path(&path), quoted(address));
        ShownChange::without_content("clone into", target)
    }

    fn add(&self, programs: &Programs, hidden: &Place) -> Result<(), Cause> {
        run_files::create_directory(hidden)?;
        @step clone to {hidden}
        if !run_files::exists(hidden)? {
            return Err(Cause::new(format!("{hidden} disappeared during the run")));
        }
        let path = hidden.path().display().to_string();
        let address = &self.request.address;
        let command = run_git::clean_command(programs, &self.program, &["clone", "--quiet", "--", address, &path])?;
        let shown = without_a_secret_path(address);
        let during = |source: Cause| source.during(format!("cloning {}", quoted(shown)));
        let output = run_git::finish_with_a_remote(command, &[(address, shown)]).map_err(during)?;
        if !output.status.success() {
            return Err(during(run_programs::refusal(&self.program.display().to_string(), &output)));
        }
        Ok(())
    }
}
{{ end -}}
