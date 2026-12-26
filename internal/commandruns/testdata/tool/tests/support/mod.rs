#![allow(dead_code)]

use std::collections::BTreeMap;
use std::fs::{self, Permissions};
use std::io::{BufRead, BufReader};
use std::os::unix::fs::{MetadataExt, PermissionsExt};
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Output, Stdio};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::Mutex;
use std::time::{Duration, Instant};

use sha2::{Digest, Sha256};

pub type Snapshot = BTreeMap<String, (u32, String)>;
pub type Recorded<'a> = (&'a str, u32, &'a str);

pub const REFUSED: i32 = 1;
pub const WENT_BACK: i32 = 2;
pub const STOPPED: i32 = 3;
pub const BUSY: i32 = 4;
pub const NOT_SENT: i32 = 5;

static NEXT: AtomicUsize = AtomicUsize::new(0);

pub struct Sandbox {
    pub root: PathBuf,
    pub home: PathBuf,
    pub state: PathBuf,
    pub cron: PathBuf,
}

pub fn each<T: Sync>(cases: &[T], work: impl Fn(&T) + Sync) {
    let next = AtomicUsize::new(0);
    std::thread::scope(|scope| {
        for _ in 0..3 * std::thread::available_parallelism().unwrap().get() {
            scope.spawn(|| {
                while let Some(case) = cases.get(next.fetch_add(1, Ordering::SeqCst)) {
                    work(case);
                }
            });
        }
    });
}

pub fn one_and_a_half_times_the_median_of(run: impl Fn() -> Duration + Sync) -> u64 {
    let times = Mutex::new(Vec::new());
    each(&[(); 200], |()| {
        let time = run().as_micros() as u64;
        times.lock().unwrap().push(time);
    });
    let mut times = times.into_inner().unwrap();
    times.sort_unstable();
    times[times.len() / 2] * 3 / 2
}

pub struct Counts<const N: usize>([AtomicUsize; N]);

impl<const N: usize> Counts<N> {
    pub fn new() -> Self {
        Self(std::array::from_fn(|_| AtomicUsize::new(0)))
    }

    pub fn add(&self, number: usize) {
        self.0[number].fetch_add(1, Ordering::SeqCst);
    }

    pub fn all(&self) -> [usize; N] {
        std::array::from_fn(|number| self.0[number].load(Ordering::SeqCst))
    }
}

pub fn put(path: &Path, mode: u32, content: &str) {
    fs::create_dir_all(path.parent().unwrap()).unwrap();
    let _ = fs::remove_file(path);
    fs::write(path, content).unwrap();
    fs::set_permissions(path, Permissions::from_mode(mode)).unwrap();
}

pub fn fake_crontab() -> PathBuf {
    let path = Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/support/fake-crontab");
    assert_eq!(fs::metadata(&path).unwrap().mode() & 0o111, 0o111);
    path
}

pub fn snapshot(directory: &Path) -> Snapshot {
    let mut found = Snapshot::new();
    let mut open = vec![directory.to_path_buf()];
    while let Some(current) = open.pop() {
        for item in fs::read_dir(&current).unwrap() {
            let path = item.unwrap().path();
            let metadata = fs::symlink_metadata(&path).unwrap();
            let name = path.strip_prefix(directory).unwrap().display().to_string();
            if !metadata.is_dir() {
                found.insert(name, (metadata.mode(), fs::read_to_string(&path).unwrap()));
            } else if !name.ends_with(".git") {
                found.insert(name, (metadata.mode(), "directory".to_string()));
                open.push(path);
            }
        }
    }
    found
}

impl Sandbox {
    pub fn empty(root: PathBuf) -> Self {
        let sandbox = Self {
            home: root.join("home"),
            state: root.join("state"),
            cron: root.join("cron-table"),
            root,
        };
        fs::create_dir_all(&sandbox.home).unwrap();
        fs::create_dir_all(&sandbox.state).unwrap();
        sandbox
    }

    pub fn next_root() -> PathBuf {
        match std::env::var_os("BOXES") {
            Some(boxes) => Self::root_below(Path::new(&boxes)),
            None => Self::root_on_the_real_disk(),
        }
    }

    pub fn root_on_the_real_disk() -> PathBuf {
        Self::root_below(Path::new(env!("CARGO_TARGET_TMPDIR")))
    }

    fn root_below(boxes: &Path) -> PathBuf {
        let number = NEXT.fetch_add(1, Ordering::SeqCst);
        boxes.join(format!("box-{}-{number}", std::process::id()))
    }

    pub fn new() -> Self {
        Self::at(Self::next_root())
    }

    pub fn at(root: PathBuf) -> Self {
        let sandbox = Self::empty(root);
        fs::create_dir_all(sandbox.home.join(".config")).unwrap();
        let written = [
            (".bashrc", 0o444, "old bashrc"),
            (".local/bin/gone", 0o555, "old gone"),
            (".local/bin/morning", 0o555, "old morning"),
        ];
        for (name, mode, content) in written {
            put(&sandbox.home.join(name), mode, content);
        }
        put(&sandbox.home.join(".vimrc"), 0o644, "same vimrc");
        put(&sandbox.home.join(".profile"), 0o600, "profile of somebody else");
        put(&sandbox.cron, 0o600, "old cron line\n");
        sandbox.record(&written);
        sandbox.list(&[
            "managed\t0444\t.bashrc\tnew bashrc",
            "managed\t0444\t.config/tmux/themes/dark.conf\tnew theme",
            "managed\t0555\t.local/bin/morning\tnew morning",
            "write\t0444\t.vimrc\tsame vimrc",
            "remove\t.local/bin/gone",
            "cron\tnew cron line",
        ]);
        sandbox
    }

    pub fn list(&self, lines: &[&str]) {
        fs::write(self.root.join("list"), lines.join("\n")).unwrap();
    }

    pub fn record(&self, written: &[Recorded]) {
        let files: Vec<serde_json::Value> = written
            .iter()
            .map(|(name, mode, content)| {
                let sum: String = Sha256::digest(content).iter().map(|byte| format!("{byte:02x}")).collect();
                serde_json::json!({
                    "place": {"root": self.home, "name": name},
                    "checksum": format!("{mode:04o} {sum}"),
                    "owner": "sample",
                })
            })
            .collect();
        let record = serde_json::json!({"version": 1, "files": files});
        put(&self.state.join("written.json"), 0o600, &record.to_string());
    }

    pub fn command(&self, arguments: &[&str]) -> Command {
        let mut command = Command::new(env!("CARGO_BIN_EXE_sample-crate"));
        command
            .args(arguments)
            .env("SAMPLE_STATE", &self.state)
            .env("SAMPLE_HOME", &self.home)
            .env("SAMPLE_REPOSITORY", self.root.join("repository"))
            .env("CRONTAB_PROGRAM", fake_crontab())
            .env("CRON_TABLE", &self.cron)
            .env("HOME", &self.root)
            .env("GIT_CONFIG_GLOBAL", "/dev/null")
            .env("GIT_CONFIG_NOSYSTEM", "1")
            .env("GIT_AUTHOR_NAME", "tester")
            .env("GIT_AUTHOR_EMAIL", "tester@example.invalid")
            .env("GIT_AUTHOR_DATE", "2026-01-01T00:00:00Z")
            .env("GIT_COMMITTER_NAME", "tester")
            .env("GIT_COMMITTER_EMAIL", "tester@example.invalid")
            .env("GIT_COMMITTER_DATE", "2026-01-01T00:00:00Z")
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped());
        command
    }

    pub fn apply(&self) -> Command {
        self.command(&["apply", &self.root.join("list").display().to_string()])
    }

    pub fn recover(&self) -> Command {
        self.command(&["recover"])
    }

    pub fn try_git(&self, directory: &Path, arguments: &[&str]) -> Output {
        let mut command = Command::new("git");
        command.arg("-C").arg(directory).args(arguments);
        for (name, value) in self.command(&[]).get_envs() {
            command.env(name, value.unwrap());
        }
        command.output().unwrap()
    }

    pub fn git(&self, directory: &Path, arguments: &[&str]) -> String {
        let output = self.try_git(directory, arguments);
        assert!(output.status.success(), "git {arguments:?}: {}", text(&output));
        String::from_utf8_lossy(&output.stdout).trim_end().to_string()
    }

    pub fn everything(&self) -> Snapshot {
        let mut all = snapshot(&self.home);
        for (name, (mode, content)) in snapshot(&self.state) {
            if name != "lock" {
                all.insert(format!("state/{name}"), (mode, content.replace(&self.root.display().to_string(), "ROOT")));
            }
        }
        all.insert("cron".to_string(), (0, fs::read_to_string(&self.cron).unwrap()));
        all
    }

    pub fn delete(self) {
        delete(&self.root);
    }
}

pub fn delete(root: &Path) {
    let deadline = Instant::now() + Duration::from_secs(20);
    while let Err(error) = fs::remove_dir_all(root) {
        assert!(Instant::now() < deadline, "a program still writes to {}: {error}", root.display());
        std::thread::sleep(Duration::from_millis(5));
    }
}

pub fn finish(mut command: Command) -> Output {
    command.output().unwrap()
}

pub fn recover_when_free(sandbox: &Sandbox) -> (Output, usize) {
    for refused in 0.. {
        let output = finish(sandbox.recover());
        if code(&output) != BUSY {
            return (output, refused);
        }
        std::thread::sleep(Duration::from_millis(2));
    }
    unreachable!()
}

pub fn code(output: &Output) -> i32 {
    output.status.code().unwrap_or(-1)
}

pub fn text(output: &Output) -> String {
    String::from_utf8_lossy(&output.stdout).to_string() + &String::from_utf8_lossy(&output.stderr)
}

pub fn stop_at(mut command: Command, step: usize) -> Option<(Child, String)> {
    let mut child = command.env("STOP_AT", step.to_string()).stdin(Stdio::piped()).spawn().unwrap();
    let mut lines = BufReader::new(child.stdout.take().unwrap());
    loop {
        let mut line = String::new();
        if lines.read_line(&mut line).unwrap() == 0 {
            child.wait().unwrap();
            return None;
        }
        if line.starts_with("stopped before step") {
            child.stdout = Some(lines.into_inner());
            return Some((child, line.trim().to_string()));
        }
    }
}

pub fn go_on(mut child: Child) -> Output {
    drop(child.stdin.take());
    child.wait_with_output().unwrap()
}

pub fn kill_at(command: Command, step: usize) -> Option<String> {
    let (mut child, line) = stop_at(command, step)?;
    child.kill().unwrap();
    child.wait().unwrap();
    Some(line)
}

pub fn steps(mut command: Command) -> Vec<String> {
    let output = command.env("TRACE", "1").output().unwrap();
    assert_eq!(code(&output), 0, "{}", text(&output));
    String::from_utf8_lossy(&output.stderr)
        .lines()
        .filter(|line| line.starts_with("step "))
        .map(String::from)
        .collect()
}

pub fn states() -> (Snapshot, Snapshot, Vec<String>) {
    let sandbox = Sandbox::new();
    let before = sandbox.everything();
    let trace = steps(sandbox.apply());
    let after = sandbox.everything();
    sandbox.delete();
    assert_ne!(before, after);
    (before, after, trace)
}

pub fn commit_step(trace: &[String]) -> usize {
    trace.iter().position(|line| line.ends_with("/run.done") && line.contains(" rename ")).unwrap() + 1
}

pub fn belongs_to_the_check(step: &str) -> bool {
    [" read ", " compare "].iter().any(|word| step.contains(word))
}

pub fn all_steps(trace: &[String]) -> Vec<usize> {
    (1..=trace.len()).collect()
}
