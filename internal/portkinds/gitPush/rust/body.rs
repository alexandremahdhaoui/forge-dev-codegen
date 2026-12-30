{{- define "system" -}}
{{ .Header }}

use {{ .CratePath }}adapter::run_git::{number_of_commits, refuse_a_bad_address, Git};
use {{ .CratePath }}adapter::run_names::{path_below, quoted};
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}adapter::run_system::Impossible;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}types::run::{GitPush, GitPushChange, ShownChange};
use {{ .CratePath }}util::addresses::without_a_secret_path;

const LETTERS_OF_A_HASH: [usize; 2] = [40, 64];

impl Impossible for GitPushChange {
    fn check(&self, programs: &Programs) -> Result<Option<ShownChange>, Cause> {
        let request = &self.request;
        let repository = path_below(&self.directory, &request.path)?;
        let git = Git::new(programs, &self.program, &repository)?;
        refuse_a_bad_address(&request.address, &repository)?;
        refuse_a_name(&request.commit)?;
        git.commit(&request.commit)?;
        git.branch(&request.branch)?;
        let known = known_commit(&git, request)?;
        let count = git.count_commits(&request.commit, known.as_deref())?;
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
        let request = &self.request;
        let repository = path_below(&self.directory, &request.path)?;
        let git = Git::new(programs, &self.program, &repository)?;
        let known = known_commit(&git, request)?.unwrap_or_default();
        let reference = git.branch(&request.branch)?;
        let only_after_the_known_commit = format!("--force-with-lease={reference}:{known}");
        let update = format!("{}:{reference}", request.commit);
        let arguments = ["push", "--quiet", &only_after_the_known_commit, &request.address, &update];
        @step push
        let output = git.with_the_remote(&request.address, &arguments)?;
        if !output.status.success() {
            return Err(git.refusal(&arguments, &output));
        }
        git.remember(&request.commit, &request.address, &request.branch)
    }
}

fn refuse_a_name(commit: &str) -> Result<(), Cause> {
    if LETTERS_OF_A_HASH.contains(&commit.len()) && commit.bytes().all(|letter| letter.is_ascii_hexdigit()) {
        return Ok(());
    }
    Err(Cause::new(format!(
        "{} is no complete hash of a commit, and a name can lead to another commit during the run",
        quoted(commit)
    )))
}

fn known_commit(git: &Git, request: &GitPush) -> Result<Option<String>, Cause> {
    let known = git.known_commit(&request.address, &request.branch)?;
    if let Some(known) = &known {
        if !git.holds(known, &request.commit)? {
            return Err(Cause::new(format!(
                "{} does not hold the commit {known}, the last known commit of {} at {}",
                request.commit,
                quoted(&request.branch),
                quoted(without_a_secret_path(&request.address))
            )));
        }
    }
    Ok(known)
}
{{ end -}}
