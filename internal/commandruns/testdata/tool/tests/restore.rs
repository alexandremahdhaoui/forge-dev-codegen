mod support;

use std::fs;
use std::path::{Path, PathBuf};
use std::process::Command;
use support::*;

struct Machine {
    sandbox: Sandbox,
    repository: PathBuf,
}

struct Pair {
    root: PathBuf,
    remote: PathBuf,
    one: Machine,
    two: Machine,
}

impl Machine {
    fn new(root: &Path, name: &str, remote: &Path) -> Self {
        let sandbox = Sandbox::empty(root.join(name));
        fs::write(&sandbox.cron, "").unwrap();
        sandbox.git(&sandbox.root, &["clone", "--quiet", &remote.display().to_string(), "repository"]);
        Self {
            repository: sandbox.root.join("repository"),
            sandbox,
        }
    }

    fn run(&self, action: &str, arguments: &[&str]) -> Command {
        let mut command = self.sandbox.command(&[&[action], arguments].concat());
        if self.sandbox.root.ends_with("two") {
            command.env("GIT_AUTHOR_DATE", "2026-01-02T00:00:00Z");
            command.env("GIT_COMMITTER_DATE", "2026-01-02T00:00:00Z");
        }
        command
    }

    fn done(&self, action: &str, arguments: &[&str]) -> String {
        let output = finish(self.run(action, arguments));
        assert_eq!(code(&output), 0, "{action} {arguments:?}: {}", text(&output));
        self.head()
    }

    fn refused(&self, action: &str, arguments: &[&str]) -> String {
        let before = self.everything();
        let output = finish(self.run(action, arguments));
        assert_eq!(code(&output), REFUSED, "{action} {arguments:?}: {}", text(&output));
        assert_eq!(self.everything(), before);
        text(&output).trim().to_string()
    }

    fn git(&self, arguments: &[&str]) -> String {
        self.sandbox.git(&self.repository, arguments)
    }

    fn head(&self) -> String {
        self.git(&["rev-parse", "HEAD"])
    }

    fn tree(&self, commit: &str) -> String {
        self.git(&["rev-parse", &format!("{commit}^{{tree}}")])
    }

    fn write(&self, name: &str, content: &str) {
        put(&self.repository.join(name), 0o644, content);
    }

    fn home(&self, name: &str) -> Option<String> {
        fs::read_to_string(self.sandbox.home.join(name)).ok()
    }

    fn everything(&self) -> (Snapshot, Snapshot, String, String) {
        (
            self.sandbox.everything(),
            snapshot(&self.repository),
            self.head(),
            self.git(&["status", "--porcelain"]),
        )
    }
}

impl Pair {
    fn new() -> Self {
        let root = Sandbox::next_root();
        let remote = root.join("remote.git");
        let seed = Sandbox::empty(root.join("seed"));
        seed.git(&root, &["init", "--quiet", "--bare", "-b", "main", "remote.git"]);
        let first = Machine::new(&root, "first", &remote);
        first.write("files/.bashrc", "bashrc 1\n");
        first.write("files/.vimrc", "vimrc 1\n");
        first.write("docs/todo.md", "note 1\n");
        first.write("cron", "0 3 * * * morning\n");
        first.git(&["add", "--all"]);
        first.git(&["commit", "--quiet", "-m", "First"]);
        first.git(&["push", "--quiet", "origin", "HEAD:refs/heads/main"]);
        let one = Machine::new(&root, "one", &remote);
        let two = Machine::new(&root, "two", &remote);
        one.done("sync", &[]);
        two.done("sync", &[]);
        assert_eq!(one.home(".bashrc").unwrap(), "bashrc 1\n");
        Self { root, remote, one, two }
    }

    fn remote_head(&self) -> String {
        self.one.sandbox.git(&self.remote, &["rev-parse", "main"])
    }

    fn delete(self) {
        delete(&self.root);
    }
}

#[test]
fn a_restore_without_a_path_makes_a_new_commit_with_the_whole_old_content() {
    let pair = Pair::new();
    let one = &pair.one;
    let good = one.head();
    one.write("files/.bashrc", "bashrc 2\n");
    one.write("files/.config/new.conf", "new\n");
    one.write("docs/todo.md", "note 2\n");
    fs::remove_file(one.repository.join("cron")).unwrap();
    fs::remove_file(one.repository.join("files/.vimrc")).unwrap();
    let bad = one.done("sync", &[]);
    assert_eq!(one.home(".vimrc"), None);
    assert_eq!(fs::read_to_string(&one.sandbox.cron).unwrap(), "");
    let new = one.done("restore", &[&good]);
    assert_eq!(one.git(&["rev-parse", "HEAD^"]), bad);
    assert_eq!(one.home(".bashrc").unwrap(), "bashrc 1\n");
    assert_eq!(one.home(".vimrc").unwrap(), "vimrc 1\n");
    assert_eq!(one.home(".config/new.conf"), None);
    assert_eq!(fs::read_to_string(&one.sandbox.cron).unwrap(), "0 3 * * * morning\n");
    assert_eq!(fs::read_to_string(one.repository.join("docs/todo.md")).unwrap(), "note 1\n");
    assert_eq!(one.tree("HEAD"), one.tree(&good));
    assert_eq!(one.git(&["status", "--porcelain"]), "");
    assert!(one.refused("restore", &[&good]).contains("nothing differs from"));
    one.done("restore", &[&bad]);
    assert_eq!(one.tree("HEAD"), one.tree(&bad));
    assert_ne!(new, one.head());
    pair.delete();
}

#[test]
fn a_restore_of_one_file_keeps_every_later_change_of_other_files() {
    let pair = Pair::new();
    let one = &pair.one;
    let good = one.head();
    one.write("files/.bashrc", "bashrc 2\n");
    one.write("files/.vimrc", "vimrc 2\n");
    one.done("sync", &[]);
    one.done("restore", &[&good, "files/.bashrc"]);
    assert_eq!(one.home(".bashrc").unwrap(), "bashrc 1\n");
    assert_eq!(one.home(".vimrc").unwrap(), "vimrc 2\n");
    one.done("restore", &["HEAD~1", "docs/todo.md", "files/.bashrc"]);
    assert!(one.refused("restore", &[&good, "files/none"]).contains("files/none exists neither now nor in"));
    assert!(one.refused("restore", &["nonsense"]).contains("nonsense names no commit"));
    pair.delete();
}

#[test]
fn a_restore_reaches_the_other_machine_and_the_next_sync_does_not_bring_the_change_back() {
    let pair = Pair::new();
    let (one, two) = (&pair.one, &pair.two);
    let good = one.head();
    one.write("files/.bashrc", "bad bashrc\n");
    one.done("sync", &[]);
    two.done("sync", &[]);
    assert_eq!(two.home(".bashrc").unwrap(), "bad bashrc\n");
    two.write("files/.vimrc", "vimrc of two\n");
    one.done("restore", &[&good]);
    let sent = one.done("sync", &[]);
    assert_eq!(pair.remote_head(), sent);
    two.done("sync", &[]);
    assert_eq!(two.home(".bashrc").unwrap(), "bashrc 1\n");
    assert_eq!(two.home(".vimrc").unwrap(), "vimrc of two\n");
    for _ in 0..3 {
        one.done("sync", &[]);
        two.done("sync", &[]);
    }
    assert_eq!(one.head(), two.head());
    assert_eq!(one.home(".bashrc").unwrap(), "bashrc 1\n");
    assert_eq!(one.home(".vimrc").unwrap(), "vimrc of two\n");
    pair.delete();
}

#[test]
fn an_unsent_edit_of_the_same_file_on_the_other_machine_conflicts_and_a_person_solves_it() {
    let pair = Pair::new();
    let (one, two) = (&pair.one, &pair.two);
    let good = one.head();
    one.write("files/.bashrc", "bad bashrc\n");
    one.done("sync", &[]);
    two.done("sync", &[]);
    two.write("files/.bashrc", "bad bashrc with an edit of two\n");
    one.done("restore", &[&good]);
    one.done("sync", &[]);
    assert!(two.refused("sync", &[]).contains("the merge has a conflict in files/.bashrc"));
    two.git(&["add", "--all"]);
    two.git(&["commit", "--quiet", "-m", "By hand"]);
    two.git(&["fetch", "--quiet", "origin"]);
    assert!(!two.sandbox.try_git(&two.repository, &["merge", "origin/main"]).status.success());
    two.write("files/.bashrc", "solved by hand\n");
    two.git(&["add", "--all"]);
    two.git(&["commit", "--quiet", "-m", "Solved"]);
    let solved = two.done("sync", &[]);
    assert_eq!(two.home(".bashrc").unwrap(), "solved by hand\n");
    assert_eq!(pair.remote_head(), solved);
    pair.delete();
}

#[test]
fn a_restore_before_a_merge_takes_back_the_changes_of_the_other_machine_too() {
    let pair = Pair::new();
    let (one, two) = (&pair.one, &pair.two);
    two.write("files/.vimrc", "vimrc of two\n");
    two.done("sync", &[]);
    one.write("files/.bashrc", "bashrc of one\n");
    let merge = one.done("sync", &[]);
    assert_eq!(one.git(&["show", "--no-patch", "--format=%P", "HEAD"]).split(' ').count(), 2);
    one.done("restore", &["main@{1}"]);
    assert_eq!(one.home(".bashrc").unwrap(), "bashrc 1\n");
    assert_eq!(one.home(".vimrc").unwrap(), "vimrc 1\n");
    one.done("sync", &[]);
    two.done("sync", &[]);
    assert_eq!(two.home(".vimrc").unwrap(), "vimrc 1\n");
    one.done("restore", &[&merge, "files/.vimrc"]);
    assert_eq!(one.home(".vimrc").unwrap(), "vimrc of two\n");
    pair.delete();
}

#[test]
fn a_restore_saves_unsaved_edits_of_the_sources_as_a_commit_first() {
    let pair = Pair::new();
    let one = &pair.one;
    let good = one.head();
    one.write("files/.bashrc", "bashrc 2\n");
    one.done("sync", &[]);
    one.write("files/.bashrc", "unsaved edit\n");
    one.done("restore", &[&good]);
    assert_eq!(one.git(&["show", "HEAD~1:files/.bashrc"]), "unsaved edit");
    assert_eq!(one.home(".bashrc").unwrap(), "bashrc 1\n");
    pair.delete();
}

#[test]
fn a_read_only_copy_that_a_program_changed_is_refused_also_when_the_restore_would_not_write_it() {
    let pair = Pair::new();
    let one = &pair.one;
    let good = one.head();
    one.write("files/.bashrc", "bashrc 2\n");
    one.done("sync", &[]);
    let vimrc = one.sandbox.home.join(".vimrc");
    put(&vimrc, 0o644, "written by a program\n");
    assert!(one.refused("restore", &[&good]).contains(".vimrc was edited after sample-tool wrote it"));
    fs::remove_file(&vimrc).unwrap();
    one.done("restore", &[&good]);
    assert_eq!(one.home(".vimrc").unwrap(), "vimrc 1\n");
    assert_eq!(one.home(".bashrc").unwrap(), "bashrc 1\n");
    put(&one.sandbox.home.join(".bashrc"), 0o644, "written by a program\n");
    assert!(one.refused("restore", &["main@{1}"]).contains(".bashrc was edited after sample-tool wrote it"));
    pair.delete();
}

#[test]
fn a_commit_that_was_never_merged_is_refused() {
    let pair = Pair::new();
    let (one, two) = (&pair.one, &pair.two);
    two.write("files/.bashrc", "unknown change\n");
    two.done("sync", &[]);
    one.git(&["fetch", "--quiet", "origin"]);
    assert!(one.refused("restore", &["origin/main"]).contains("origin/main was never part of"));
    pair.delete();
}

#[test]
fn the_reference_log_names_the_state_before_each_run() {
    let pair = Pair::new();
    let one = &pair.one;
    let first = one.head();
    one.write("files/.bashrc", "bashrc 2\n");
    let second = one.done("sync", &[]);
    one.done("sync", &[]);
    one.write("files/.bashrc", "bashrc 3\n");
    one.done("sync", &[]);
    assert_eq!(one.git(&["rev-parse", "main@{1}"]), second);
    assert_eq!(one.git(&["rev-parse", "main@{2}"]), first);
    assert_eq!(one.git(&["reflog", "-1", "--format=%gs", "main"]), "sync");
    pair.delete();
}

#[test]
fn a_kill_at_each_step_of_a_restore_ends_in_the_state_before_or_after() {
    let build = || {
        let pair = Pair::new();
        let good = pair.one.head();
        pair.one.write("files/.bashrc", "bashrc 2\n");
        pair.one.write("files/.config/new.conf", "new\n");
        fs::remove_file(pair.one.repository.join("cron")).unwrap();
        pair.one.done("sync", &[]);
        (pair, good)
    };
    let (pair, good) = build();
    let before = pair.one.everything();
    let trace = steps(pair.one.run("restore", &[&good]));
    let after = pair.one.everything();
    pair.delete();
    let commit = commit_step(&trace);
    each(&all_steps(&trace), |&step| {
        let (pair, good) = build();
        kill_at(pair.one.run("restore", &[&good]), step).unwrap();
        assert_eq!(code(&finish(pair.one.sandbox.recover())), 0);
        let wanted = if step <= commit { &before } else { &after };
        assert_eq!(&pair.one.everything(), wanted, "{}", trace[step - 1]);
        pair.delete();
    });
    println!("REPORT kill at each step of a restore: {} cases, commit is step {commit}", trace.len());
}
