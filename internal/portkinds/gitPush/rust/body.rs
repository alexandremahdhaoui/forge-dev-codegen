{{- define "system" -}}
{{ .Header }}

use {{ .CratePath }}adapter::run_git::{refuse_an_option, Git};
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}adapter::run_system::Impossible;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{GitPushChange, ShownChange};

impl Impossible for GitPushChange {
    fn show(&self) -> ShownChange {
        let request = &self.request;
        ShownChange {
            action: "push".to_string(),
            target: format!("{} to {} on {}", request.commit, request.branch, request.remote),
            before: None,
            after: None,
        }
    }

    fn send(&self, programs: &Programs) -> Result<(), Cause> {
        let git = Git {
            programs,
            program: &self.program,
            repository: &self.repository,
        };
        refuse_an_option(&self.request.remote)?;
        @step push
        let commit = git.commit(&self.request.commit)?;
        let update = format!("{commit}:refs/heads/{}", self.request.branch);
        git.in_the_terminal(&["push", "--quiet", &self.request.remote, &update])
    }
}
{{ end -}}
