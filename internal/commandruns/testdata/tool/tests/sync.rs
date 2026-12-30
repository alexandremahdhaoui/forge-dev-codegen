mod support;

use std::fs::{self, Permissions};
use std::os::unix::fs::PermissionsExt;
use std::os::unix::process::CommandExt;
use std::path::PathBuf;
use std::process::Command;
use std::sync::Mutex;
use std::time::{Duration, Instant};
use support::*;

struct Machines {
    sandbox: Sandbox,
    repository: PathBuf,
    remote: PathBuf,
}

#[derive(Debug, PartialEq, Clone)]
struct Place {
    files: Snapshot,
    head: String,
    status: String,
}

impl Machines {
    fn new() -> Self {
        Self::at(Sandbox::next_root())
    }

    fn at(root: PathBuf) -> Self {
        let sandbox = Sandbox::empty(root);
        put(&sandbox.home.join(".bashrc"), 0o444, "old bashrc");
        put(&sandbox.home.join(".vimrc"), 0o444, "same vimrc");
        put(&sandbox.cron, 0o600, "0 5 * * * old\n");
        sandbox.record(&[(".bashrc", 0o444, "old bashrc"), (".vimrc", 0o444, "same vimrc")]);
        let root = sandbox.root.clone();
        let (remote, repository, other) = (root.join("remote.git"), root.join("repository"), root.join("other"));
        sandbox.git(&root, &["init", "--quiet", "--bare", "-b", "main", "remote.git"]);
        sandbox.git(&root, &["clone", "--quiet", "remote.git", "other"]);
        put(&other.join("files/.bashrc"), 0o644, "old bashrc");
        put(&other.join("files/.vimrc"), 0o644, "same vimrc");
        put(&other.join("resources/old.yaml"), 0o644, "old resource");
        put(&other.join("cron"), 0o644, "0 5 * * * old\n");
        let machines = Self {
            sandbox,
            repository,
            remote,
        };
        machines.send_from_the_other_machine("First");
        machines.sandbox.git(&root, &["clone", "--quiet", "remote.git", "repository"]);
        put(&other.join("files/.bashrc"), 0o644, "bashrc from the other machine");
        put(&other.join("files/.config/tmux.conf"), 0o644, "tmux from the other machine");
        put(&other.join("cron"), 0o644, "0 5 * * * new\n");
        fs::remove_file(other.join("resources/old.yaml")).unwrap();
        machines.send_from_the_other_machine("Other machine");
        put(&machines.repository.join("files/.vimrc"), 0o644, "vimrc edited here");
        put(&machines.repository.join("notes/todo.md"), 0o644, "note written here");
        machines.sandbox.git(&machines.repository, &["add", "notes/todo.md"]);
        machines
    }

    fn send_from_the_other_machine(&self, message: &str) {
        let other = self.sandbox.root.join("other");
        self.sandbox.git(&other, &["add", "--all"]);
        self.sandbox.git(&other, &["commit", "--quiet", "-m", message]);
        self.sandbox.git(&other, &["push", "--quiet", "origin", "HEAD:refs/heads/main"]);
    }

    fn sync(&self) -> Command {
        self.sandbox.command(&["sync"])
    }

    fn local(&self) -> Place {
        let mut files = self.sandbox.everything();
        for (name, value) in snapshot(&self.repository) {
            files.insert(format!("repository/{name}"), value);
        }
        Place {
            files,
            head: self.sandbox.git(&self.repository, &["rev-parse", "HEAD"]),
            status: self.sandbox.git(&self.repository, &["status", "--porcelain"]),
        }
    }

    fn remote_head(&self) -> String {
        self.sandbox.git(&self.remote, &["rev-parse", "main"])
    }
}

#[test]
fn a_sync_reaches_the_same_state_and_the_same_commit_on_the_real_disk_and_in_the_boxes() {
    let real = places_at(Sandbox::root_on_the_real_disk());
    let boxes = places_at(Sandbox::next_root());
    assert_eq!((real.0, real.1, real.2.len()), (boxes.0, boxes.1, boxes.2.len()));
}

fn places() -> (Place, Place, Vec<String>) {
    places_at(Sandbox::next_root())
}

fn places_at(root: PathBuf) -> (Place, Place, Vec<String>) {
    let machines = Machines::at(root);
    let before = machines.local();
    let trace = steps(machines.sync());
    let after = machines.local();
    assert_eq!(machines.remote_head(), after.head);
    assert_eq!(after.status, "");
    assert_eq!(before.status, " M files/.vimrc\nA  notes/todo.md");
    assert_eq!(after.files[".bashrc"].1, "bashrc from the other machine");
    assert_eq!(after.files[".vimrc"].1, "vimrc edited here");
    assert_eq!(after.files["cron"].1, "0 5 * * * new\n");
    assert_eq!(after.files["repository/files/.config/tmux.conf"].1, "tmux from the other machine");
    assert!(!after.files.contains_key("repository/resources/old.yaml"));
    machines.sandbox.delete();
    (before, after, trace)
}

#[test]
fn one_list_holds_a_whole_sync_and_every_kill_ends_before_or_after() {
    let (before, after, trace) = places();
    let commit = commit_step(&trace);
    let cases = Counts::<2>::new();
    each(&all_steps(&trace), |&step| {
        let machines = Machines::new();
        kill_at(machines.sync(), step).unwrap();
        assert_eq!(code(&finish(machines.sandbox.recover())), 0);
        let wanted = if step <= commit { &before } else { &after };
        assert_eq!(&machines.local(), wanted, "{}", trace[step - 1]);
        assert_ne!(machines.remote_head(), after.head);
        let output = finish(machines.sync());
        assert_eq!(code(&output), 0, "{}", text(&output));
        assert_eq!(machines.local(), after);
        assert_eq!(machines.remote_head(), after.head);
        cases.add(usize::from(step > commit));
        machines.sandbox.delete();
    });
    assert!(trace.last().unwrap().ends_with("push"));
    println!("REPORT sync has {} steps, commit is step {commit}, the push is the last step", trace.len());
    println!("REPORT kill in sync, before and after, the next sync always finishes: {:?}", cases.all());
}

#[test]
fn a_signal_to_the_program_and_to_git_at_a_random_time_never_ends_in_a_mixed_state() {
    let (before, after, _) = places();
    let at_the_first_step = |machines: &Machines| {
        let mut command = machines.sync();
        command.process_group(0);
        stop_at(command, 1).unwrap().0
    };
    let longest = one_and_a_half_times_the_median_of(|| {
        let machines = Machines::new();
        let child = at_the_first_step(&machines);
        let start = Instant::now();
        go_on(child);
        let time = start.elapsed();
        machines.sandbox.delete();
        time
    });
    let numbers: Vec<u64> = (0..300).collect();
    for signal in ["-INT", "-KILL"] {
        let results = Counts::<3>::new();
        let blocked = Mutex::new(Vec::new());
        each(&numbers, |number| {
            let machines = Machines::new();
            let mut child = at_the_first_step(&machines);
            drop(child.stdin.take());
            std::thread::sleep(Duration::from_micros(number * 7919 % longest));
            let group = format!("-{}", child.id());
            let _ = Command::new("kill").args([signal, "--", &group]).output().unwrap();
            child.wait().unwrap();
            let (output, _) = recover_when_free(&machines.sandbox);
            if code(&output) == 0 {
                let found = machines.local();
                assert!(found == before || found == after, "{signal}: {found:?}");
                results.add(usize::from(found == after));
            } else {
                results.add(2);
                blocked.lock().unwrap().push(text(&output));
            }
            machines.sandbox.delete();
        });
        let [back, finished, person] = results.all();
        println!("REPORT {signal} to the whole group within {longest} microseconds: {back} before, {finished} after, {person} need a person, 0 mixed {:?}", blocked.lock().unwrap());
    }
}

#[test]
fn a_kill_during_the_recovery_of_a_sync_is_recovered_by_the_next_start() {
    let (before, after, trace) = places();
    let commit = commit_step(&trace);
    let cases = Counts::<1>::new();
    let steps: Vec<usize> = ((commit - 12)..=trace.len()).collect();
    each(&steps, |&step| {
        for second in 1.. {
            let machines = Machines::new();
            kill_at(machines.sync(), step).unwrap();
            let killed = kill_at(machines.sandbox.recover(), second).is_some();
            assert_eq!(code(&finish(machines.sandbox.recover())), 0);
            let wanted = if step <= commit { &before } else { &after };
            assert_eq!(&machines.local(), wanted, "steps {step} and {second}");
            machines.sandbox.delete();
            if !killed {
                break;
            }
            cases.add(0);
        }
    });
    println!("REPORT kill in sync and in its recovery: {:?}", cases.all());
}

#[test]
fn an_error_at_each_step_of_a_sync_goes_back_or_leaves_only_the_push() {
    let (before, after, trace) = places();
    let commit = commit_step(&trace);
    each(&all_steps(&trace), |&step| {
        let machines = Machines::new();
        let mut command = machines.sync();
        command.env("FAIL_AT", step.to_string());
        let exit = code(&finish(command));
        if step > commit {
            finish(machines.sandbox.recover());
        }
        let wanted = if step <= commit { &before } else { &after };
        assert_eq!(&machines.local(), wanted, "{}", trace[step - 1]);
        let expected = match step {
            step if belongs_to_the_check(&trace[step - 1]) => REFUSED,
            step if step <= commit => WENT_BACK,
            step if step == trace.len() => NOT_SENT,
            _ => STOPPED,
        };
        assert_eq!(exit, expected, "{}", trace[step - 1]);
        machines.sandbox.delete();
    });
    println!("REPORT error in sync: {}", trace.len());
}

#[test]
fn a_push_that_the_remote_rejects_keeps_the_local_result_and_the_next_sync_repeats_it() {
    let (_, _, trace) = places();
    let machines = Machines::new();
    let (child, line) = stop_at(machines.sync(), trace.len()).unwrap();
    assert!(line.ends_with("push"));
    put(&machines.sandbox.root.join("other/resources/late.yaml"), 0o644, "late");
    machines.send_from_the_other_machine("Late");
    let output = go_on(child);
    assert_eq!(code(&output), NOT_SENT, "{}", text(&output));
    assert!(text(&output).contains("the files are written and push "), "{}", text(&output));
    assert_eq!(fs::read_to_string(machines.sandbox.home.join(".vimrc")).unwrap(), "vimrc edited here");
    assert_eq!(code(&finish(machines.sync())), 0);
    assert_eq!(machines.local().head, machines.remote_head());
    assert_eq!(fs::read_to_string(machines.repository.join("resources/late.yaml")).unwrap(), "late");
    println!("REPORT rejected push repeated: 1");
    machines.sandbox.delete();
}

#[test]
fn every_push_gets_its_try_and_a_program_stops_the_run() {
    let machines = Machines::new();
    let branch = |name: &str| machines.sandbox.try_git(&machines.remote, &["rev-parse", "--verify", "--quiet", name]);
    machines.sandbox.git(&machines.remote, &["branch", "taken", "main"]);
    machines.sandbox.list(&["push\tmain", "push\tfirst", "push\ttaken", "push\tsecond"]);
    let output = finish(machines.sandbox.apply());
    assert_eq!(code(&output), NOT_SENT, "{}", text(&output));
    assert!(branch("first").status.success() && branch("second").status.success(), "{}", text(&output));
    let text_of_the_run = text(&output);
    let first = "the files are written and 2 changes failed, start the command again:";
    let remote = machines.sandbox.git(&machines.repository, &["config", "--get", "remote.origin.url"]);
    let failed = |branch: &str| format!("\n  push 1 commit of repository, branch {branch} to {remote}: running git push in ");
    assert!(text_of_the_run.contains(first), "{text_of_the_run}");
    assert!(text_of_the_run.contains(&failed("main")) && text_of_the_run.contains(&failed("taken")), "{text_of_the_run}");
    assert_eq!(text_of_the_run.matches("(stale info)").count(), 2, "{text_of_the_run}");

    let marker = machines.sandbox.root.join("started");
    let start = format!("run\ttouch {}\tvalue", marker.display());
    machines.sandbox.list(&["push\tmain", "push\tthird", &start, "push\tfourth"]);
    let output = finish(machines.sandbox.apply());
    assert_eq!(code(&output), NOT_SENT, "{}", text(&output));
    let text_of_the_run = text(&output);
    assert!(text_of_the_run.contains("the files are written and 1 change failed, start the command again:"), "{text_of_the_run}");
    assert!(text_of_the_run.contains(&failed("main")), "{text_of_the_run}");
    let skipped = format!("\n  not started: start sh -c \"touch {}\", with the variables SECRET", marker.display());
    assert!(text_of_the_run.contains(&skipped), "{text_of_the_run}");
    assert!(text_of_the_run.contains("\n  not started: push 1 commit of repository, branch fourth"), "{text_of_the_run}");
    assert!(branch("third").status.success(), "{}", text(&output));
    assert!(!marker.exists() && !branch("fourth").status.success(), "{}", text(&output));

    machines.sandbox.list(&["run\texit 3\tvalue", "push\tfifth"]);
    let output = finish(machines.sandbox.apply());
    assert_eq!(code(&output), NOT_SENT, "{}", text(&output));
    assert!(!branch("fifth").status.success(), "{}", text(&output));
    println!("REPORT a failed push and a failed program: 3");
    machines.sandbox.delete();
}

#[test]
fn a_commit_made_after_a_kill_is_never_removed() {
    let (_, _, trace) = places();
    let commit = commit_step(&trace);
    let kept = Counts::<2>::new();
    let steps: Vec<usize> = (1..=commit).collect();
    each(&steps, |&step| {
        let machines = Machines::new();
        kill_at(machines.sync(), step).unwrap();
        machines.sandbox.git(&machines.repository, &["commit", "--quiet", "--allow-empty", "-m", "By hand"]);
        let head = machines.local().head;
        let output = finish(machines.sandbox.recover());
        assert_eq!(code(&output), 0);
        assert_eq!(machines.local().head, head, "{}", trace[step - 1]);
        kept.add(usize::from(text(&output).contains("refs/heads/main in ")));
        machines.sandbox.delete();
    });
    println!("REPORT commit by hand after a kill: {commit}, not reported and reported as kept {:?}", kept.all());
}

fn save_the_changed_file(machines: &Machines) {
    put(&machines.repository.join("files/.bashrc"), 0o644, "USER EDIT");
}

fn save_the_removed_file(machines: &Machines) {
    put(&machines.repository.join("resources/old.yaml"), 0o644, "USER EDIT");
}

fn commit_by_hand(machines: &Machines) {
    machines.sandbox.git(&machines.repository, &["commit", "--quiet", "--allow-empty", "-m", "USER EDIT"]);
}

fn stage_by_hand(machines: &Machines) {
    let path = machines.repository.join("files/.vimrc");
    put(&path, 0o644, "USER EDIT");
    machines.sandbox.git(&machines.repository, &["add", "files/.vimrc"]);
    put(&path, 0o644, "vimrc edited here");
}

fn read_in_the_repository(machines: &Machines, name: &str) -> String {
    fs::read_to_string(machines.repository.join(name)).unwrap_or_default()
}

#[test]
fn a_change_by_hand_in_the_repository_at_any_step_of_a_sync_is_never_lost_in_silence() {
    type Change = fn(&Machines);
    type Kept = fn(&Machines, &str) -> bool;
    let changes: [(&str, Change, Kept); 4] = [
        ("a changed file", save_the_changed_file, |machines, _| read_in_the_repository(machines, "files/.bashrc") == "USER EDIT"),
        ("a removed file", save_the_removed_file, |machines, _| read_in_the_repository(machines, "resources/old.yaml") == "USER EDIT"),
        ("a commit", commit_by_hand, |machines, _| {
            machines.sandbox.git(&machines.repository, &["log", "--format=%s", "HEAD"]).contains("USER EDIT")
        }),
        ("a staged version", stage_by_hand, |machines, shown| {
            let staged = machines.sandbox.git(&machines.repository, &["show", ":files/.vimrc"]);
            staged == "USER EDIT" || shown.contains("the staged version of files/.vimrc in ")
        }),
    ];
    let (_, _, trace) = places();
    let mut cases = Vec::new();
    for change in &changes {
        cases.extend(all_steps(&trace).into_iter().map(|step| (change, step)));
    }
    let results = Counts::<6>::new();
    let lost = Mutex::new(Vec::new());
    each(&cases, |&((name, change, kept), step)| {
        let machines = Machines::new();
        let (child, line) = stop_at(machines.sync(), step).unwrap();
        change(&machines);
        let output = go_on(child);
        results.add(code(&output) as usize);
        assert_eq!(code(&finish(machines.sandbox.recover())), 0, "{name}: {line}");
        if !kept(&machines, &text(&output)) {
            lost.lock().unwrap().push(format!("{name}: {line}"));
        }
        machines.sandbox.delete();
    });
    let lost = lost.into_inner().unwrap();
    let [finished, refused, back, open, _, unsent] = results.all();
    println!("REPORT change by hand during a sync: {}, refused {refused}, finished {finished}, went back {back}, open {open}, not sent {unsent}, lost {}", cases.len(), lost.len());
    assert!(lost.is_empty(), "{lost:#?}");
}

#[test]
fn a_file_keeps_its_permissions_and_a_new_file_follows_the_umask_of_the_user() {
    let machines = Machines::new();
    let mode = |name: &str| fs::metadata(machines.repository.join(name)).unwrap().permissions().mode() & 0o777;
    fs::set_permissions(machines.repository.join("files/.bashrc"), Permissions::from_mode(0o600)).unwrap();
    let sync = machines.sync();
    let mut command = Command::new("sh");
    command.args(["-c", "umask 077; exec \"$0\" sync"]).arg(sync.get_program());
    command.envs(sync.get_envs().filter_map(|(name, value)| Some((name, value?))));
    let output = finish(command);
    assert_eq!(code(&output), 0, "{}", text(&output));
    assert_eq!(fs::read_to_string(machines.repository.join("files/.bashrc")).unwrap(), "bashrc from the other machine");
    assert_eq!((mode("files/.bashrc"), mode("files/.config/tmux.conf")), (0o600, 0o600));
    println!("REPORT permissions kept: 2");
    machines.sandbox.delete();
}

#[test]
fn only_a_file_that_comes_from_a_commit_is_shown_as_a_part_of_the_history() {
    let machines = Machines::new();
    let output = text(&finish(machines.sync()));
    let files: Vec<&str> = output.lines().filter(|line| line.contains("mode_after: Some")).collect();
    let tracked = |line: &&str| line.contains(" tracked\"");
    assert!(files.iter().any(tracked) && !files.iter().all(tracked), "{output}");
    for line in &files {
        assert!(line.contains(&format!("from_history: {}", tracked(line))), "{line}");
    }
    println!("REPORT shown files with their origin: {}", files.len());
    machines.sandbox.delete();
}

#[test]
fn a_hidden_file_that_a_recovery_kept_never_enters_a_commit() {
    let (_, _, trace) = places();
    let step = trace.iter().position(|line| line.contains("check the old file") && line.ends_with("repository/files/.bashrc")).unwrap() + 1;
    let machines = Machines::new();
    kill_at(machines.sync(), step).unwrap();
    put(&machines.repository.join("notes/mine.md"), 0o644, "written by hand");
    fs::write(machines.repository.join("files/.bashrc"), "bashrc by hand").unwrap();
    let output = finish(machines.sandbox.recover());
    assert!(text(&output).contains("another version of "), "{}", text(&output));
    let hidden = |names: String| names.contains(".sample-tool-");
    assert!(hidden(machines.sandbox.git(&machines.repository, &["status", "--porcelain"])));
    fs::write(machines.repository.join("files/.bashrc"), "bashrc from the other machine").unwrap();
    let output = finish(machines.sync());
    assert_eq!(code(&output), 0, "{}", text(&output));
    assert!(text(&output).contains("action: \"leave\", target: \"files/..bashrc.sample-tool-"), "{}", text(&output));
    let sent = machines.sandbox.git(&machines.remote, &["ls-tree", "-r", "--name-only", "main"]);
    assert!(sent.contains("notes/mine.md") && !hidden(sent.clone()), "{sent}");
    println!("REPORT kept hidden file left out of the commit: 1");
    machines.sandbox.delete();
}

#[test]
fn a_file_of_the_user_with_a_name_like_a_hidden_file_survives_every_sync() {
    let machines = Machines::new();
    let names = [".notes.sample-tool-2026", ".notes.sample-tool-1798069249955111041"];
    for name in names {
        put(&machines.sandbox.root.join("other/files").join(name), 0o644, "notes of the user");
    }
    machines.send_from_the_other_machine("Notes");
    for _ in 0..2 {
        put(&machines.repository.join("notes/todo.md"), 0o644, "another edit");
        let output = finish(machines.sync());
        assert_eq!(code(&output), 0, "{}", text(&output));
        assert!(!text(&output).contains("\"leave\""), "{}", text(&output));
        let sent = machines.sandbox.git(&machines.remote, &["ls-tree", "-r", "--name-only", "main"]);
        for name in names {
            assert!(sent.contains(&format!("files/{name}")), "{sent}");
            assert_eq!(fs::read_to_string(machines.sandbox.home.join(name)).unwrap(), "notes of the user");
        }
    }
    println!("REPORT files of the user with a name like a hidden file kept: {}", names.len());
    machines.sandbox.delete();
}

#[test]
fn a_file_that_became_a_directory_on_the_other_machine_arrives_after_the_user_moves_the_named_files() {
    let machines = Machines::new();
    let other = machines.sandbox.root.join("other");
    fs::remove_file(other.join("files/.bashrc")).unwrap();
    put(&other.join("files/.bashrc/part"), 0o644, "part");
    machines.send_from_the_other_machine("Directory");
    for path in [machines.repository.join("files/.bashrc"), machines.sandbox.home.join(".bashrc")] {
        let before = machines.local();
        let output = finish(machines.sync());
        assert_eq!(code(&output), REFUSED, "{}", text(&output));
        let named = format!("{} is a file, and a directory is needed there, move the file away and start the command again", path.display());
        assert!(text(&output).contains(&named), "{}", text(&output));
        assert_eq!(machines.local(), before);
        fs::rename(&path, machines.sandbox.root.join("moved")).unwrap();
    }
    let output = finish(machines.sync());
    assert_eq!(code(&output), 0, "{}", text(&output));
    assert_eq!(fs::read_to_string(machines.sandbox.home.join(".bashrc/part")).unwrap(), "part");
    println!("REPORT file that became a directory arrives after two named actions: 1");
    machines.sandbox.delete();
}

#[test]
fn a_directory_of_repositories_that_is_not_absolute_is_refused_by_name() {
    let machines = Machines::new();
    let before = machines.local();
    let mut command = machines.sync();
    command.current_dir(&machines.sandbox.root).env("SAMPLE_DATA", "data");
    let output = finish(command);
    assert_eq!(code(&output), REFUSED, "{}", text(&output));
    assert!(text(&output).contains("data is not an absolute path"), "{}", text(&output));
    assert_eq!(machines.local(), before);
    println!("REPORT relative directory refused: 1");
    machines.sandbox.delete();
}

#[test]
fn a_refused_sync_never_writes_the_index_of_the_user() {
    let machines = Machines::new();
    put(&machines.sandbox.home.join(".vimrc"), 0o644, "edited in the home directory");
    let same = fs::File::open(machines.repository.join("files/.bashrc")).unwrap();
    same.set_modified(std::time::UNIX_EPOCH).unwrap();
    let index = || fs::read(machines.repository.join(".git/index")).unwrap();
    let before = index();
    let output = finish(machines.sync());
    assert_eq!(code(&output), REFUSED, "{}", text(&output));
    assert!(text(&output).contains(".vimrc was edited after"), "{}", text(&output));
    assert!(index() == before, "the refused run wrote the index");
    println!("REPORT index after a refused sync: 1");
    machines.sandbox.delete();
}

#[test]
fn a_merge_conflict_is_refused_before_any_change() {
    let machines = Machines::new();
    put(&machines.repository.join("files/.bashrc"), 0o644, "bashrc edited here");
    let before = machines.local();
    let output = finish(machines.sync());
    assert_eq!(code(&output), REFUSED, "{}", text(&output));
    assert!(text(&output).contains("the merge has a conflict in files/.bashrc"), "{}", text(&output));
    assert_eq!(machines.local(), before);
    println!("REPORT merge conflict refused: 1");
    machines.sandbox.delete();
}
