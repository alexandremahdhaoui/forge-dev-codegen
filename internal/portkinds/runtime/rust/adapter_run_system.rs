{{ .Header }}

use std::fs::{DirBuilder, File, Metadata, OpenOptions, TryLockError};
use std::os::unix::fs::{DirBuilderExt, MetadataExt, OpenOptionsExt};
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex, PoisonError};
use std::time::{Duration, Instant};

{{ if .Journal -}}
use {{ .CratePath }}adapter::run_journal::{Journal, Plan{{ if .Restores }}, Restore{{ end }}};
{{ end -}}
use {{ .CratePath }}adapter::run_names::{quoted_path, refuse_a_relative_path};
use {{ .CratePath }}adapter::run_programs::Programs;
use {{ .CratePath }}port::failure::Cause;
use {{ .CratePath }}port::run::{CheckedRun, Run, RunError};
use {{ .CratePath }}types::run::{Change, RunReport, ShownChange};
{{- if .Impossibles }}

pub struct Checked {
    pub shown: ShownChange,
    pub address: String,
}

pub trait Impossible: Send {
    fn check(&self, programs: &Programs) -> Result<Option<Checked>, Cause>;
    fn send(&self, programs: &Programs, checked: &Checked) -> Result<(), Cause>;

    fn is_independent(&self) -> bool {
        false
    }
}
{{- end }}

const LONGEST_PREVIEW: Duration = Duration::from_millis(500);
const PAUSE: Duration = Duration::from_millis(5);

#[derive(Clone)]
pub struct RunSystem {
    state_dir: PathBuf,
    lock: Arc<Mutex<Option<File>>>,
    prints_to_stderr: bool,
}

struct CheckedRunSystem {
    run: RunSystem,
    announcements: Vec<ShownChange>,
    failures: Vec<String>,
{{- if .Journal }}
    plan: Plan,
{{- end }}
{{- if .Impossibles }}
    sends: Vec<(Checked, Box<dyn Impossible>)>,
{{- end }}
}

impl RunSystem {
    pub fn new(state_dir: impl Into<PathBuf>) -> Self {
        Self {
            state_dir: state_dir.into(),
            lock: Arc::default(),
            prints_to_stderr: false,
        }
    }

    pub fn whose_programs_print_to_stderr(self) -> Self {
        Self {
            prints_to_stderr: true,
            ..self
        }
    }

    fn take_lock(&self) -> Result<(), RunError> {
        let mut held = self.lock.lock().unwrap_or_else(PoisonError::into_inner);
        if held.is_some() {
            return Ok(());
        }
        let refused = |source| RunError::Refused { source };
        refuse_a_relative_path(&self.state_dir).map_err(refused)?;
        let path = self.state_dir.join("lock");
        loop {
            DirBuilder::new()
                .recursive(true)
                .mode(0o700)
                .create(&self.state_dir)
                .map_err(|error| refused(Cause::of(format!("creating {}", quoted_path(&self.state_dir)), error)))?;
            let file = OpenOptions::new()
                .create(true)
                .append(true)
                .read(true)
                .mode(0o600)
                .open(&path)
                .map_err(|error| refused(Cause::of(format!("opening {}", quoted_path(&path)), error)))?;
            match lock_when_no_preview_reads(&file) {
                Ok(()) if is_still_at(&file, &path) => {
                    *held = Some(file);
                    return Ok(());
                }
                Ok(()) => {}
                Err(TryLockError::WouldBlock) => return Err(RunError::Busy),
                Err(TryLockError::Error(error)) => {
                    return Err(refused(Cause::of(format!("locking {}", quoted_path(&path)), error)))
                }
            }
        }
    }
{{- if .ReplacesEditedFiles }}

    fn release_lock(&self) {
        *self.lock.lock().unwrap_or_else(PoisonError::into_inner) = None;
    }
{{- end }}

    fn programs(&self) -> Result<Programs, Cause> {
        match &*self.lock.lock().unwrap_or_else(PoisonError::into_inner) {
            Some(lock) => lock
                .try_clone()
                .map(|lock| Programs::that_hold(lock, self.prints_to_stderr))
                .map_err(|error| Cause::of("sharing the lock", error)),
            None => Ok(Programs::default()),
        }
    }
}

fn lock_when_no_preview_reads(file: &File) -> Result<(), TryLockError> {
    let deadline = Instant::now() + LONGEST_PREVIEW;
    loop {
        match file.try_lock() {
            Err(TryLockError::WouldBlock) if Instant::now() < deadline => std::thread::sleep(PAUSE),
            result => return result,
        }
    }
}

fn is_still_at(file: &File, path: &Path) -> bool {
    let number = |facts: &Metadata| (facts.dev(), facts.ino());
    matches!((file.metadata(), path.metadata()), (Ok(held), Ok(there)) if number(&held) == number(&there))
}

impl Run for RunSystem {
    fn recover(&self) -> Result<RunReport, RunError> {
        self.take_lock()?;
{{- if .Journal }}
        let refused = |source| RunError::Refused { source };
        let programs = self.programs().map_err(refused)?;
        let journal = Journal {
            state_dir: &self.state_dir,
            programs: &programs,
        };
        journal.refuse_a_log_that_cannot_be_read().map_err(refused)?;
        journal.recover().map_err(|source| RunError::Stopped { source })
{{- else }}
        Ok(RunReport::default())
{{- end }}
    }

    fn check(&self, changes: Vec<Change>) -> Result<Box<dyn CheckedRun>, RunError> {
        let refused = |source| RunError::Refused { source };
        refuse_a_relative_path(&self.state_dir).map_err(refused)?;
{{- if or .Restores .Impossibles }}
        let programs = self.programs().map_err(refused)?;
{{- end }}
{{- if .Journal }}
        let mut plan = Plan::new(&self.state_dir).map_err(refused)?;
{{- end }}
{{- if .ReplacesEditedFiles }}
        for change in &changes {
            match change {
                Change::Force(is_forced) => plan.force(*is_forced),
                Change::LeaveFilesOf { owner, hint } => plan.leave_files_of(owner, hint).map_err(refused)?,
{{- range .Restores }}{{ if eq . "RemoveOtherManagedFiles" }}
                Change::RemoveOtherManagedFiles(change) => plan.read_owners(&change.request.owners).map_err(refused)?,
{{- end }}{{ end }}
                _ => {}
            }
        }
{{- end }}
{{- if .Impossibles }}
        let mut sends: Vec<(Checked, Box<dyn Impossible>)> = Vec::new();
{{- end }}
        let mut announcements = Vec::new();
        let mut failures = Vec::new();
        for change in changes {
            match change {
                Change::Announcement(text) => announcements.push(ShownChange::announcement(text)),
                Change::FailAfter(text) => failures.push(text),
{{- if .ReplacesEditedFiles }}
                Change::Force(_) | Change::LeaveFilesOf { .. } => {}
{{- end }}
{{- range .Keeps }}
                Change::{{ . }}(change) => plan.keep(Box::new(change)).map_err(refused)?,
{{- end }}
{{- range .Restores }}
                Change::{{ . }}(change) => change.plan(&programs, &mut plan).map_err(refused)?,
{{- end }}
{{- range .Impossibles }}
                Change::{{ . }}(change) => {
                    if let Some(checked) = change.check(&programs).map_err(refused)? {
                        sends.push((checked, Box::new(change)));
                    }
                }
{{- end }}
            }
        }
{{- if .Journal }}
        let plan = plan.finish().map_err(refused)?;
        for directory in plan.replaced_directories() {
            announcements.push(ShownChange::announcement(format!(
                "{directory} leads to another directory now, so each installed file below it counts as edited by the user"
            )));
        }
        for (file, reason) in plan.left() {
            announcements.push(ShownChange::announcement(format!("error: {file} stays as it is, {reason}")));
            failures.push(format!("{file} was not changed"));
        }
{{- end }}
        Ok(Box::new(CheckedRunSystem {
            run: self.clone(),
            announcements,
            failures,
{{- if .Journal }}
            plan,
{{- end }}
{{- if .Impossibles }}
            sends,
{{- end }}
        }))
    }

    fn warning(&self) -> Option<String> {
        let lock = File::open(self.state_dir.join("lock"));
        let is_held = |lock: &File| matches!(lock.try_lock_shared(), Err(TryLockError::WouldBlock));
        if !self.state_dir.is_dir() || lock.as_ref().is_ok_and(is_held) {
            return None;
        }
{{- if .Journal }}
        let programs = Programs::default();
        let journal = Journal {
            state_dir: &self.state_dir,
            programs: &programs,
        };
        match journal.holds_a_stopped_run() {
            Ok(true) => Some(
                "The last command stopped before its end. The next command that changes something completes or undoes its changes".to_string(),
            ),
            Ok(false) => None,
            Err(cause) => Some(cause.chain()),
        }
{{- else }}
        None
{{- end }}
    }
}

impl CheckedRun for CheckedRunSystem {
    fn show(&self) -> Vec<ShownChange> {
        let mut shown = self.announcements.clone();
{{- if .Journal }}
        shown.extend_from_slice(self.plan.shown());
{{- end }}
{{- if .Impossibles }}
        shown.extend(self.sends.iter().map(|(checked, _)| checked.shown.clone()));
{{- end }}
        shown
    }

    fn failures(&self) -> Vec<String> {
        self.failures.clone()
    }

    fn perform(self: Box<Self>) -> Result<RunReport, RunError> {
        self.run.take_lock()?;
        let programs = self.run.programs().map_err(|source| RunError::Refused { source })?;
{{- if .Journal }}
        let journal = Journal {
            state_dir: &self.run.state_dir,
            programs: &programs,
        };
        if journal.holds_a_stopped_run().map_err(|source| RunError::Refused { source })? {
            let source = Cause::new("a stopped run waits for its recovery");
            return Err(RunError::Refused { source });
        }
        let report = journal.perform(&self.plan)?;
{{- else }}
        let report = RunReport::default();
{{- end }}
{{- if .Impossibles }}
        send_all(&self.sends, &programs)?;
{{- end }}
{{- if .ReplacesEditedFiles }}
        if self.plan.removed_every_installed_file() {
            let is_removed = journal.remove_a_state_with_only_a_lock();
            if is_removed.map_err(|source| RunError::Stopped { source })? {
                self.run.release_lock();
            }
        }
{{- end }}
        Ok(report)
    }
}
{{- if .Impossibles }}

fn send_all(sends: &[(Checked, Box<dyn Impossible>)], programs: &Programs) -> Result<(), RunError> {
    let mut failed: Vec<(String, Cause)> = Vec::new();
    let mut not_started = String::new();
    let mut is_stopped = false;
    for (checked, send) in sends {
        let action = format!("{} {}", checked.shown.action, checked.shown.target);
        is_stopped = is_stopped || (!failed.is_empty() && !send.is_independent());
        if is_stopped {
            not_started += &format!("\n  not started: {action}");
            continue;
        }
        if let Err(source) = send.send(programs, checked) {
            is_stopped = !send.is_independent();
            failed.push((action, source));
        }
    }
    let count = failed.len();
    let Some((action, source)) = failed.pop() else {
        return Ok(());
    };
    if count == 1 && not_started.is_empty() {
        return Err(RunError::NotSent { action, source });
    }
    failed.push((action, source));
    let lines: String = failed
        .iter()
        .map(|(action, source)| format!("\n  {action}: {}", source.chain()))
        .collect();
    let changes = if count == 1 { "change" } else { "changes" };
    Err(RunError::NotSent {
        action: format!("{count} {changes}"),
        source: Cause::new(lines + &not_started),
    })
}
{{- end }}
