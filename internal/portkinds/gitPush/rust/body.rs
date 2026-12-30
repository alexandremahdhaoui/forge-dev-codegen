{{- define "system" -}}
{{ .Header }}

use {{ .CratePath }}adapter::run_git::{refuse_a_bad_address, Git};
use {{ .CratePath }}adapter::run_names::{path_below, quoted, quoted_path};
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}adapter::run_system::Impossible;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{GitPushChange, ShownChange};

impl Impossible for GitPushChange {
    fn check(&self, programs: &Programs) -> Result<(), Cause> {
        let repository = path_below(&self.directory, &self.request.path)?;
        let git = Git::new(programs, &self.program, &repository)?;
        refuse_a_bad_address(&self.request.address, &repository)?;
        git.commit(&self.request.commit)?;
        git.branch(&self.request.branch).map(|_| ())
    }

    fn show(&self) -> ShownChange {
        let request = &self.request;
        let target = format!(
            "{}: {} to {} on {}",
            quoted_path(&self.directory.join(&request.path)),
            quoted(&request.commit),
            quoted(&request.branch),
            quoted(&request.address)
        );
        ShownChange::without_content("push from", target)
    }

    fn is_independent(&self) -> bool {
        true
    }

    fn send(&self, programs: &Programs) -> Result<(), Cause> {
        let repository = path_below(&self.directory, &self.request.path)?;
        let git = Git::new(programs, &self.program, &repository)?;
        let (address, branch) = (&self.request.address, &self.request.branch);
        let commit = git.commit(&self.request.commit)?;
        let update = format!("{commit}:{}", git.branch(branch)?);
        @step push
        git.in_the_terminal(&["push", "--quiet", address, &update])?;
        git.remember(&commit, address, branch)
    }
}
{{ end -}}
