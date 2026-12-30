{{- define "system" -}}
{{ .Header }}

use {{ .CratePath }}adapter::run_git::{number_of_commits, refuse_a_bad_address, Git};
use {{ .CratePath }}adapter::run_names::{path_below, quoted};
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}adapter::run_system::Impossible;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{GitPushChange, ShownChange};

impl Impossible for GitPushChange {
    fn check(&self, programs: &Programs) -> Result<Option<ShownChange>, Cause> {
        let request = &self.request;
        let repository = path_below(&self.directory, &request.path)?;
        let git = Git::new(programs, &self.program, &repository)?;
        refuse_a_bad_address(&request.address, &repository)?;
        let commit = git.commit(&request.commit)?;
        git.branch(&request.branch)?;
        let known = git.known_commit(&request.address, &request.branch)?;
        let count = git.count_commits(&commit, known.as_deref())?;
        let target = format!(
            "{} of {}, branch {}",
            number_of_commits(count),
            quoted(&request.path),
            quoted(&request.branch)
        );
        Ok((count > 0).then(|| ShownChange::without_content("push", target)))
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
