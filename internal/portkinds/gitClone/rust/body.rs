{{- define "system" -}}
{{ .Header }}

use {{ .CratePath }}adapter::run_files::{self, Place};
use {{ .CratePath }}adapter::run_git;
use {{ .CratePath }}adapter::run_journal::Keep;
use {{ .CratePath }}adapter::run_names::{quoted, quoted_path};
use {{ .CratePath }}adapter::run_programs::{self, Programs};
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{GitCloneChange, ShownChange};

impl Keep for GitCloneChange {
    fn place(&self) -> Result<Place, Cause> {
        run_git::refuse_an_option(&self.request.address)?;
        let place = Place::new(&self.directory, &self.request.path)?;
        if holds_a_secret(&self.request.address) {
            return Err(Cause::new(format!(
                "the address for {place} holds a user name or a password, use a credential helper of git"
            )));
        }
        run_programs::refuse_a_missing_program(&self.program, None)?;
        Ok(place)
    }

    fn show(&self) -> ShownChange {
        let path = self.directory.join(&self.request.path);
        let target = format!("{}: {}", quoted_path(&path), quoted(&self.request.address));
        ShownChange::without_content("clone into", target)
    }

    fn add(&self, programs: &Programs, hidden: &Place) -> Result<(), Cause> {
        run_files::create_directory(hidden)?;
        @step clone to {hidden}
        if !run_files::exists(hidden)? {
            return Err(Cause::new(format!("{hidden} disappeared during the run")));
        }
        let path = hidden.path().display().to_string();
        let arguments = ["clone", "--quiet", "--", &self.request.address, &path];
        run_programs::answer(run_git::clean_command(programs, &self.program, &arguments)?)
            .map(|_| ())
            .map_err(|source| source.during(format!("cloning {}", quoted(&self.request.address))))
    }
}

fn holds_a_secret(address: &str) -> bool {
    let Some((scheme, rest)) = address.split_once("://") else {
        return false;
    };
    let host = rest.split('/').next().unwrap_or_default();
    host.rsplit_once('@').is_some_and(|(user, _)| scheme != "ssh" || user.contains(':'))
}
{{ end -}}
