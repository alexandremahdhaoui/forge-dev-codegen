{{- define "system" -}}
{{ .Header }}

use {{ .CratePath }}adapter::run_git::Git;
use {{ .CratePath }}adapter::run_names::{quoted, quoted_path};
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}adapter::run_system::Impossible;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{GitPushChange, ShownChange};

impl GitPushChange {
    fn update(&self, git: &Git) -> Result<String, Cause> {
        let commit = git.commit(&self.request.commit)?;
        let branch = git.branch(&self.request.branch)?;
        Ok(format!("{commit}:{branch}"))
    }
}

impl Impossible for GitPushChange {
    fn check(&self, programs: &Programs) -> Result<(), Cause> {
        let git = Git::new(programs, &self.program, &self.repository)?;
        git.refuse_an_unknown_remote(&self.request.remote)?;
        self.update(&git).map(|_| ())
    }

    fn show(&self) -> ShownChange {
        let request = &self.request;
        let target = format!(
            "{}: {} to {} on {}",
            quoted_path(&self.repository),
            quoted(&request.commit),
            quoted(&request.branch),
            quoted(&request.remote)
        );
        ShownChange::without_content("push from", target)
    }

    fn is_independent(&self) -> bool {
        true
    }

    fn send(&self, programs: &Programs) -> Result<(), Cause> {
        let git = Git::new(programs, &self.program, &self.repository)?;
        @step push
        git.in_the_terminal(&["push", "--quiet", &self.request.remote, &self.update(&git)?])
    }
}
{{ end -}}
