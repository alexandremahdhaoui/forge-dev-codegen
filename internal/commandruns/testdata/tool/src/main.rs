#![allow(dead_code)]

mod adapter;
mod port;
mod steps;
mod types;
mod util;

use std::collections::BTreeSet;
use std::error::Error;
use std::path::{Path, PathBuf};
use std::process::{Command, ExitCode};

use adapter::run_journal::files_that_differ_from_the_record;
use adapter::run_system::RunSystem;
use adapter::sample_reads_system::SampleReadsSystem;
use port::run::{Run, RunError};
use port::sample_reads::SampleReads;
use types::run::{
    BuiltCommit, CommitContent, CommittedFile, Fetched, FileContent, GitBuildCommit, GitBuildMerge, GitClone,
    GitFetch, GitMoveBranch, GitPush, ReadFile, RemoveManagedFile, RunProgram, RunReport, Variable, WriteCronTable, WriteFile,
    WriteManagedFile,
};
use types::sample_ports::{SampleChanges, SampleSettings};

const REPOSITORY: &str = "repository";

type Failure = Box<dyn Error>;

struct Controller {
    state: PathBuf,
    settings: SampleSettings,
    reads: SampleReadsSystem,
}

fn variable(name: &str) -> PathBuf {
    std::env::var_os(name).unwrap_or_default().into()
}

impl Controller {
    fn new() -> Self {
        let settings = SampleSettings {
            crontab_program: variable("CRONTAB_PROGRAM"),
            data_dir: variable("SAMPLE_DATA"),
            git_program: "git".into(),
            home_dir: variable("SAMPLE_HOME"),
            shell_program: "sh".into(),
        };
        Self {
            state: variable("SAMPLE_STATE"),
            reads: SampleReadsSystem::new(settings.clone()),
            settings,
        }
    }

    fn apply(&self, list: &str) -> Result<SampleChanges, Failure> {
        let mut changes = SampleChanges::new(&self.settings);
        for line in std::fs::read_to_string(list)?.lines() {
            match line.split('\t').collect::<Vec<_>>().as_slice() {
                ["write", mode, path, content] => changes.write_file_in_home_dir(WriteFile {
                    path: path.to_string(),
                    mode: u32::from_str_radix(mode, 8)?,
                    content: content.as_bytes().to_vec(),
                    known: self.known_file(path),
                }),
                ["managed", mode, path, content] => changes.write_managed_file_in_home_dir(WriteManagedFile {
                    path: path.to_string(),
                    mode: u32::from_str_radix(mode, 8)?,
                    content: content.as_bytes().to_vec(),
                    owner: "sample".to_string(),
                }),
                ["remove", path] => changes.remove_managed_file_in_home_dir(RemoveManagedFile {
                    path: path.to_string(),
                    owner: "sample".to_string(),
                }),
                ["cron", table] => changes.write_cron_table_with_crontab_program(WriteCronTable {
                    table: format!("{table}\n").into_bytes(),
                    known: self.reads.read_cron_table_with_crontab_program()?,
                }),
                ["clone", address, path] => changes.git_clone_in_home_dir(GitClone {
                    address: address.to_string(),
                    path: path.to_string(),
                }),
                ["push", branch] => changes.git_push_in_data_dir(GitPush {
                    path: REPOSITORY.to_string(),
                    commit: self.git(&["rev-parse", "HEAD"])?,
                    address: self.address()?,
                    branch: branch.to_string(),
                }),
                ["run", script, value] => changes.run_program_shell_program(RunProgram {
                    arguments: vec!["-c".to_string(), script.to_string()],
                    environment: vec![Variable {
                        name: "SECRET".to_string(),
                        value: value.to_string(),
                    }],
                }),
                _ => return Err(format!("unknown line {line}").into()),
            }
        }
        Ok(changes)
    }

    fn known_file(&self, path: &str) -> Option<FileContent> {
        let path = path.to_string();
        self.reads.read_file_in_home_dir(ReadFile { path }).ok().flatten()
    }

    fn local_edits(&self) -> Result<BuiltCommit, Failure> {
        Ok(self.reads.git_build_commit_in_data_dir(GitBuildCommit {
            path: REPOSITORY.to_string(),
            parent: "HEAD".to_string(),
            content: CommitContent::WorkingDirectory,
            message: "Local edits".to_string(),
            sign: false,
        })?)
    }

    fn address(&self) -> Result<String, Failure> {
        self.git(&["config", "--get", "remote.origin.url"])
    }

    fn git(&self, arguments: &[&str]) -> Result<String, Failure> {
        let output = Command::new("git")
            .arg("-C")
            .arg(self.settings.data_dir.join(REPOSITORY))
            .args(arguments)
            .output()?;
        Ok(String::from_utf8(output.stdout)?.trim().to_string())
    }

    fn sync(&self) -> Result<SampleChanges, Failure> {
        let fetched = self.reads.git_fetch_in_data_dir(GitFetch {
            path: REPOSITORY.to_string(),
            address: self.address()?,
            branch: "main".to_string(),
            allowed_signers: None,
        })?;
        let Fetched::Fetched { commit: theirs } = fetched else {
            return Err(format!("the fetch answered {fetched:?}").into());
        };
        let local = self.local_edits()?;
        let new = self.reads.git_build_merge_in_data_dir(GitBuildMerge {
            path: REPOSITORY.to_string(),
            ours: local.commit.clone(),
            theirs: theirs.clone(),
            message: "Merge".to_string(),
            sign: false,
        })?;
        let mut changes = self.move_to(local.commit, &new, "sync")?;
        if new.commit != theirs {
            changes.git_push_in_data_dir(GitPush {
                path: REPOSITORY.to_string(),
                commit: new.commit,
                address: self.address()?,
                branch: "main".to_string(),
            });
        }
        Ok(changes)
    }

    fn restore(&self, commit: &str, paths: &[String]) -> Result<SampleChanges, Failure> {
        let local = self.local_edits()?;
        let new = self.reads.git_build_commit_in_data_dir(GitBuildCommit {
            path: REPOSITORY.to_string(),
            parent: local.commit.clone(),
            content: CommitContent::OldCommit {
                commit: commit.to_string(),
                paths: paths.to_vec(),
            },
            message: format!("Restore {commit}"),
            sign: false,
        })?;
        self.move_to(local.commit, &new, "restore")
    }

    fn move_to(&self, from: String, new: &BuiltCommit, message: &str) -> Result<SampleChanges, Failure> {
        let mut changes = SampleChanges::new(&self.settings);
        changes.git_move_branch_in_data_dir(GitMoveBranch {
            path: REPOSITORY.to_string(),
            from,
            to: new.commit.clone(),
            message: message.to_string(),
        });
        let mut old = self.written_files()?;
        for (name, file) in &new.files {
            if let Some(path) = name.strip_prefix("files/") {
                old.remove(path);
                changes.write_managed_file_in_home_dir(WriteManagedFile {
                    path: path.to_string(),
                    mode: 0o444,
                    content: file.content.clone(),
                    owner: "sample".to_string(),
                });
            }
        }
        for path in old {
            changes.remove_managed_file_in_home_dir(RemoveManagedFile {
                path,
                owner: "sample".to_string(),
            });
        }
        if !self.settings.crontab_program.as_os_str().is_empty() {
            let table = new.files.get("cron").map(|CommittedFile { content, .. }| content.clone());
            changes.write_cron_table_with_crontab_program(WriteCronTable {
                table: table.unwrap_or_default(),
                known: self.reads.read_cron_table_with_crontab_program()?,
            });
        }
        Ok(changes)
    }

    fn written_files(&self) -> Result<BTreeSet<String>, Failure> {
        let file = self.state.join("written.json");
        if !file.exists() {
            return Ok(BTreeSet::new());
        }
        let written: serde_json::Value = serde_json::from_slice(&std::fs::read(file)?)?;
        let files = written["files"].as_array().cloned().unwrap_or_default();
        Ok(files
            .iter()
            .filter_map(|file| file["place"]["name"].as_str().map(String::from))
            .collect())
    }
}

fn report(done: &RunReport) {
    for kept in &done.kept {
        println!("kept {kept}");
    }
}

fn execute(arguments: &[String]) -> Result<(), Failure> {
    let controller = Controller::new();
    let run = RunSystem::new(Path::new(&controller.state));
    if arguments.first().is_some_and(|action| action == "warning") {
        println!("{}", run.warning().unwrap_or_default());
        return Ok(());
    }
    if arguments.first().is_some_and(|action| action == "differing") {
        println!("{:?}", files_that_differ_from_the_record(Path::new(&controller.state))?);
        return Ok(());
    }
    report(&run.recover()?);
    let changes = match arguments {
        [action] if action == "recover" => return Ok(()),
        [action, list] if action == "apply" => controller.apply(list)?,
        [action] if action == "sync" => controller.sync()?,
        [action, commit, paths @ ..] if action == "restore" => controller.restore(commit, paths)?,
        _ => return Err("unknown command".into()),
    };
    let checked = run.check(changes.into_list())?;
    for shown in checked.show() {
        println!("shown {shown:?}");
    }
    report(&checked.perform()?);
    Ok(())
}

fn chain(error: &dyn Error) -> String {
    match error.source() {
        Some(source) => format!("{error}: {}", chain(source)),
        None => error.to_string(),
    }
}

fn main() -> ExitCode {
    let arguments: Vec<String> = std::env::args().skip(1).collect();
    let Err(failure) = execute(&arguments) else {
        return ExitCode::SUCCESS;
    };
    eprintln!("{}", chain(&*failure));
    ExitCode::from(match failure.downcast_ref::<RunError>() {
        None | Some(RunError::Refused { .. }) => 1,
        Some(RunError::WentBack { report: done, .. }) => {
            report(done);
            2
        }
        Some(RunError::Stopped { .. }) => 3,
        Some(RunError::Busy) => 4,
        Some(RunError::NotSent { .. }) => 5,
    })
}
