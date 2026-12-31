mod support;

use std::fs::{self, Permissions};
use std::io::Write;
use std::os::unix::fs::{symlink, PermissionsExt};
use std::path::Path;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Mutex;
use std::thread::sleep;
use std::time::{Duration, Instant};
use support::*;

type Edit = fn(&Path);

const HIDDEN: &str = ".sample-tool-";
const EDITED: [&str; 5] = [".bashrc", ".config/tmux/themes/dark.conf", ".local/bin/gone", ".local/bin/morning", ".vimrc"];
const EDITS: [(&str, Edit); 2] = [("in place", append), ("by rename", replace)];

#[test]
fn a_finished_run_reaches_the_wanted_state_and_a_second_run_changes_nothing() {
    let (_, after, trace) = states();
    assert_eq!(after[".bashrc"], (0o100444, "new bashrc".to_string()));
    assert_eq!(after[".vimrc"], (0o100444, "same vimrc".to_string()));
    assert_eq!(after[".config/tmux/themes/dark.conf"], (0o100444, "new theme".to_string()));
    assert_eq!(after["cron"].1, "new cron line\n");
    assert!(!after.contains_key(".local/bin/gone"));
    let written: serde_json::Value = serde_json::from_str(&after["state/written.json"].1).unwrap();
    let names: Vec<&str> = written["files"].as_array().unwrap().iter().map(|file| file["place"]["name"].as_str().unwrap()).collect();
    assert_eq!(names, [".bashrc", ".config/tmux/themes/dark.conf", ".local/bin/morning"]);
    assert_eq!(after.keys().filter(|name| name.starts_with("state/")).count(), 1);
    let sandbox = Sandbox::new();
    finish(sandbox.apply());
    let second = steps(sandbox.apply());
    assert!(second.iter().all(|step| belongs_to_the_check(step)), "{second:#?}");
    let checks = trace.iter().filter(|step| belongs_to_the_check(step)).count();
    assert!(checks > 0);
    println!("REPORT steps of one run: {}, {checks} of them belong to the check, commit is step {}", trace.len(), commit_step(&trace));
    sandbox.delete();
}

#[test]
fn a_run_and_a_recovery_take_the_same_steps_to_the_same_state_on_the_real_disk_and_in_the_boxes() {
    let [real, boxes] = [Sandbox::root_on_the_real_disk, Sandbox::next_root].map(|next_root| {
        let finished = Sandbox::at(next_root());
        let trace: Vec<String> = steps(finished.apply())
            .iter()
            .map(|line| line.replace(&finished.root.display().to_string(), "ROOT"))
            .map(|line| line.replace(|letter: char| letter.is_ascii_digit(), ""))
            .collect();
        let after = finished.everything();
        finished.delete();
        let recovered: Vec<Snapshot> = (1..=trace.len())
            .step_by(7)
            .map(|step| {
                let sandbox = Sandbox::at(next_root());
                kill_at(sandbox.apply(), step).unwrap();
                assert_eq!(code(&finish(sandbox.recover())), 0);
                let found = sandbox.everything();
                sandbox.delete();
                found
            })
            .collect();
        (trace.len(), trace, after, recovered)
    });
    assert_eq!(real, boxes);
    println!("REPORT the real disk and the boxes agree on {} steps and {} recoveries", real.0, real.3.len());
}

#[test]
fn the_record_differs_from_the_disk_only_after_an_edit_or_a_removal() {
    let sandbox = Sandbox::new();
    finish(sandbox.apply());
    let differing = |expected: &[&str]| {
        let paths: Vec<String> = expected.iter().map(|name| sandbox.home.join(name).display().to_string()).collect();
        let output = text(&finish(sandbox.command(&["differing"])));
        assert!(output.lines().any(|line| line == format!("{paths:?}")), "{paths:?}\n{output}");
    };
    differing(&[]);
    put(&sandbox.home.join(".bashrc"), 0o444, "edited");
    fs::remove_file(sandbox.home.join(".local/bin/morning")).unwrap();
    differing(&[".bashrc", ".local/bin/morning"]);
    sandbox.delete();
}

#[test]
fn the_list_shows_the_old_and_the_new_mode_of_every_file() {
    let sandbox = Sandbox::new();
    let output = text(&finish(sandbox.apply()));
    let modes = |name: &str| {
        let line = output.lines().find(|line| line.starts_with("shown ") && line.contains(name)).unwrap();
        line.split_once("mode_before: ").unwrap().1.to_string()
    };
    let shown = |before: Option<u32>, after: Option<u32>| format!("{before:?}, mode_after: {after:?} }}");
    assert_eq!(modes(".bashrc"), shown(Some(0o444), Some(0o444)));
    assert_eq!(modes(".vimrc"), shown(Some(0o644), Some(0o444)));
    assert_eq!(modes("dark.conf"), shown(None, Some(0o444)));
    assert_eq!(modes("gone"), shown(Some(0o555), None));
    assert_eq!(modes("the cron table"), shown(None, None));
    sandbox.delete();
}

#[test]
fn a_kill_before_each_step_ends_in_the_state_before_or_after() {
    let (before, after, trace) = states();
    let commit = commit_step(&trace);
    let cases = Counts::<2>::new();
    each(&all_steps(&trace), |&step| {
        let sandbox = Sandbox::new();
        kill_at(sandbox.apply(), step).unwrap();
        let warned = text(&finish(sandbox.command(&["warning"])));
        let done = |words: &str, name: &str| trace[..step - 1].iter().any(|line| line.contains(words) && line.ends_with(name));
        let logged = done(" rename ", "/run.stage") && !done(" remove ", "/run.done");
        assert_eq!(warned.contains("The last command stopped before its end"), logged, "{}", trace[step - 1]);
        let output = finish(sandbox.recover());
        assert_eq!(code(&output), 0, "step {step}: {}", text(&output));
        let wanted = if step <= commit { &before } else { &after };
        assert_eq!(&sandbox.everything(), wanted, "{}", trace[step - 1]);
        cases.add(usize::from(step > commit));
        sandbox.delete();
    });
    println!("REPORT kill at each step: back to before and finished {:?}", cases.all());
}

#[test]
fn a_kill_during_recovery_is_recovered_by_the_next_start() {
    let (before, after, trace) = states();
    let commit = commit_step(&trace);
    let cases = Counts::<1>::new();
    each(&all_steps(&trace), |&step| {
        for second in 1.. {
            let sandbox = Sandbox::new();
            kill_at(sandbox.apply(), step).unwrap();
            let killed = kill_at(sandbox.recover(), second).is_some();
            let output = finish(sandbox.recover());
            assert_eq!(code(&output), 0, "steps {step} {second}: {}", text(&output));
            let wanted = if step <= commit { &before } else { &after };
            assert_eq!(&sandbox.everything(), wanted, "steps {step} and {second}");
            sandbox.delete();
            if !killed {
                break;
            }
            cases.add(0);
        }
    });
    println!("REPORT kill of a run and kill of its recovery: {:?}", cases.all());
}

#[test]
fn an_error_at_each_step_goes_back_at_once() {
    let (before, after, trace) = states();
    let commit = commit_step(&trace);
    let cases = Counts::<2>::new();
    each(&all_steps(&trace), |&step| {
        let sandbox = Sandbox::new();
        let mut command = sandbox.apply();
        command.env("FAIL_AT", step.to_string());
        let output = finish(command);
        let at = &trace[step - 1];
        assert!(text(&output).contains("injected failure"), "{at}: {}", text(&output));
        if step <= commit {
            let exit = if belongs_to_the_check(at) { REFUSED } else { WENT_BACK };
            assert_eq!(code(&output), exit, "{at}: {}", text(&output));
            assert_eq!(sandbox.everything(), before, "{at}");
        } else {
            assert_eq!(code(&output), STOPPED, "{at}: {}", text(&output));
            assert_eq!(code(&finish(sandbox.recover())), 0);
            assert_eq!(sandbox.everything(), after, "{at}");
        }
        cases.add(usize::from(step > commit));
        sandbox.delete();
    });
    println!("REPORT error at each step: refused or went back and finished later {:?}", cases.all());
}

fn without_a_home() -> Sandbox {
    let mut sandbox = Sandbox::empty(Sandbox::next_root());
    fs::remove_dir(&sandbox.home).unwrap();
    sandbox.home = sandbox.root.join("users/one");
    sandbox.list(&["managed\t0444\t.bashrc\tnew bashrc", "write\t0600\t.config/tmux/theme\tnew theme"]);
    sandbox
}

fn files_of(sandbox: &Sandbox) -> Snapshot {
    let mut found = snapshot(&sandbox.root);
    found.remove("state/lock");
    for (_, content) in found.values_mut() {
        *content = content.replace(&sandbox.root.display().to_string(), "ROOT");
    }
    found
}

#[test]
fn a_kill_or_an_error_at_each_step_without_a_home_directory_ends_in_the_state_before_or_after() {
    let sandbox = without_a_home();
    let before = files_of(&sandbox);
    let list = text(&finish(sandbox.apply()));
    let target = format!("action: \"create the directory\", target: \"{}\"", sandbox.home.display());
    assert_eq!(list.lines().filter(|line| line.contains(&target)).count(), 1, "{list}");
    let after = files_of(&sandbox);
    sandbox.delete();
    let sandbox = without_a_home();
    let trace = steps(sandbox.apply());
    assert_eq!(files_of(&sandbox), after);
    assert_eq!(after["users/one/.config/tmux/theme"].1, "new theme");
    sandbox.delete();
    let commit = commit_step(&trace);
    let mut cases: Vec<(usize, bool)> = all_steps(&trace).into_iter().map(|step| (step, true)).collect();
    cases.extend(all_steps(&trace).into_iter().map(|step| (step, false)));
    let results = Counts::<2>::new();
    each(&cases, |&(step, kill)| {
        let sandbox = without_a_home();
        if kill {
            kill_at(sandbox.apply(), step).unwrap();
        } else {
            let mut command = sandbox.apply();
            command.env("FAIL_AT", step.to_string());
            finish(command);
        }
        let output = finish(sandbox.recover());
        let at = &trace[step - 1];
        assert_eq!(code(&output), 0, "{at}: {}", text(&output));
        let wanted = if step <= commit { &before } else { &after };
        assert_eq!(&files_of(&sandbox), wanted, "{at}");
        results.add(usize::from(step > commit));
        sandbox.delete();
    });
    println!("REPORT kill and error without a home directory, before and after: {:?}", results.all());
}

fn that_removes_every_installed_file() -> Sandbox {
    let sandbox = Sandbox::new();
    sandbox.list(&["remove\t.bashrc", "remove\t.local/bin/gone", "remove\t.local/bin/morning"]);
    sandbox
}

fn files_without_an_empty_state(sandbox: &Sandbox) -> Snapshot {
    let mut found = files_of(sandbox);
    if !found.keys().any(|name| name.starts_with("state/")) {
        found.remove("state");
    }
    found
}

#[test]
fn no_installed_file_is_without_the_record_or_the_log_at_any_step_of_the_run_that_removes_all_of_them() {
    let sandbox = that_removes_every_installed_file();
    let before = files_of(&sandbox);
    let trace = steps(sandbox.apply());
    let after = files_of(&sandbox);
    assert!(!sandbox.state.exists());
    assert!(!after.contains_key("home/.bashrc") && after.contains_key("home/.profile"));
    sandbox.delete();
    let commit = commit_step(&trace);
    let every_step = all_steps(&trace);
    let cases: Vec<(usize, bool)> = every_step.iter().flat_map(|&step| [(step, true), (step, false)]).collect();
    each(&cases, |&(step, kill)| {
        let sandbox = that_removes_every_installed_file();
        if kill {
            kill_at(sandbox.apply(), step).unwrap();
        } else {
            let mut command = sandbox.apply();
            command.env("FAIL_AT", step.to_string());
            finish(command);
        }
        let at = &trace[step - 1];
        let found = files_of(&sandbox);
        let is_installed = |name: &&str| found.contains_key(&format!("home/{name}"));
        let is_known = |name: &String| name.starts_with("state/run.") || name == "state/written.json";
        if [".bashrc", ".local/bin/gone", ".local/bin/morning"].iter().any(is_installed) {
            assert!(found.keys().any(is_known), "{at}: {found:?}");
        }
        let output = finish(sandbox.recover());
        assert_eq!(code(&output), 0, "{at}: {}", text(&output));
        let wanted = if step <= commit { &before } else { &after };
        assert_eq!(&files_without_an_empty_state(&sandbox), wanted, "{at}");
        sandbox.delete();
    });
    println!("REPORT kill and error at {} steps of the run that removes every installed file", every_step.len());
}

#[test]
fn a_kill_at_a_random_time_ends_in_the_state_before_or_after() {
    let (before, after, trace) = states();
    let longest = one_and_a_half_times_the_median_of(|| {
        let sandbox = Sandbox::new();
        let start = Instant::now();
        finish(sandbox.apply());
        let time = start.elapsed();
        sandbox.delete();
        time
    });
    let numbers: Vec<u64> = (0..2000).collect();
    let cases = Counts::<4>::new();
    each(&numbers, |number| {
        let sandbox = Sandbox::new();
        let mut child = sandbox.apply().spawn().unwrap();
        sleep(Duration::from_micros(number * 7919 % longest));
        let _ = child.kill();
        child.wait().unwrap();
        let found = sandbox.everything();
        if found != before && found != after {
            cases.add(2);
        }
        let (output, refused) = recover_when_free(&sandbox);
        if refused > 0 {
            cases.add(3);
        }
        assert_eq!(code(&output), 0, "{}", text(&output));
        let found = sandbox.everything();
        assert!(found == before || found == after, "case {number}: {found:?}");
        cases.add(usize::from(found == after));
        sandbox.delete();
    });
    let [back, finished, in_the_middle, waited] = cases.all();
    assert!(in_the_middle > trace.len(), "only {in_the_middle} kills hit a run in the middle");
    println!("REPORT random kill within {longest} microseconds: {back} before, {finished} after, {in_the_middle} hit a half finished run, {waited} waited for a started program");
}

#[test]
fn a_crontab_program_that_outlives_the_killed_run_blocks_the_recovery_until_it_ends() {
    let (before, after, _) = states();
    let blocked = Counts::<1>::new();
    let delays: Vec<u64> = (0..32).map(|number| 400 + number * 200).collect();
    each(&delays, |delay| {
        let sandbox = Sandbox::new();
        let mut child = sandbox.apply().env("CRON_DELAY", "1.5").spawn().unwrap();
        sleep(Duration::from_millis(*delay));
        child.kill().unwrap();
        child.wait().unwrap();
        if code(&finish(sandbox.recover())) == BUSY {
            blocked.add(0);
        }
        let (output, _) = recover_when_free(&sandbox);
        assert_eq!(code(&output), 0);
        let found = sandbox.everything();
        assert!(found == before || found == after, "{found:?}");
        sandbox.delete();
    });
    let [blocked] = blocked.all();
    assert!(blocked > 0);
    println!("REPORT kill with a slow crontab: {}, the first recovery was refused {blocked} times", delays.len());
}

fn append(path: &Path) {
    if save_in_place(path).is_err() {
        replace(path);
    }
}

fn replace(path: &Path) {
    if path.parent().is_some_and(Path::exists) {
        save_by_rename(path).unwrap();
    }
}

fn save_in_place(path: &Path) -> std::io::Result<()> {
    let permissions = fs::metadata(path)?.permissions();
    fs::set_permissions(path, Permissions::from_mode(0o644))?;
    let mut file = fs::OpenOptions::new().append(true).open(path)?;
    file.write_all(b" USER EDIT")?;
    file.set_permissions(permissions)
}

fn save_by_rename(path: &Path) -> std::io::Result<()> {
    let new = path.with_file_name("editor-file");
    fs::write(&new, "USER EDIT")?;
    fs::rename(new, path)
}

fn edits_at(steps: &[usize]) -> Vec<(&'static str, &'static str, Edit, usize)> {
    let mut cases = Vec::new();
    for name in EDITED {
        for (style, edit) in EDITS {
            cases.extend(steps.iter().map(|step| (name, style, edit, *step)));
        }
    }
    cases
}

fn holds_the_edit(path: &Path) -> bool {
    fs::read_to_string(path).is_ok_and(|content| content.contains("USER EDIT"))
}

fn somewhere_holds_the_edit(sandbox: &Sandbox) -> bool {
    sandbox.everything().values().any(|(_, content)| content.contains("USER EDIT"))
}

#[test]
fn an_edit_between_a_kill_and_the_recovery_is_never_overwritten() {
    let (before, after, trace) = states();
    let cases = Counts::<1>::new();
    each(&edits_at(&all_steps(&trace)), |(name, _, edit, step)| {
        let sandbox = Sandbox::new();
        kill_at(sandbox.apply(), *step).unwrap();
        let path = sandbox.home.join(name);
        edit(&path);
        if !path.exists() {
            return sandbox.delete();
        }
        let edited = fs::read_to_string(&path).unwrap();
        assert!(edited.contains("USER EDIT"));
        assert_eq!(code(&finish(sandbox.recover())), 0);
        assert_eq!(fs::read_to_string(&path).unwrap(), edited, "{name} at {step}");
        let mut found = sandbox.everything();
        found.retain(|key, _| !key.contains(HIDDEN));
        let same_as = |wanted: &Snapshot| {
            let (mut wanted, mut found) = (wanted.clone(), found.clone());
            for part in Path::new(name).ancestors() {
                wanted.remove(&part.display().to_string());
                found.remove(&part.display().to_string());
            }
            wanted == found
        };
        assert!(same_as(&before) || same_as(&after), "{name} at {step}: {found:?}");
        cases.add(0);
        sandbox.delete();
    });
    println!("REPORT edit between kill and recovery: {:?}", cases.all());
}

#[test]
fn an_edit_at_any_step_of_the_run_is_at_its_place_afterwards() {
    let (_, _, trace) = states();
    let results = Counts::<6>::new();
    let lost = Mutex::new(Vec::new());
    each(&edits_at(&all_steps(&trace)), |(name, style, edit, step)| {
        let sandbox = Sandbox::new();
        let (child, line) = stop_at(sandbox.apply(), *step).unwrap();
        let path = sandbox.home.join(name);
        edit(&path);
        let edited = path.exists();
        let exit = code(&go_on(child));
        assert_eq!(code(&finish(sandbox.recover())), 0);
        if edited {
            results.add(exit as usize);
            if !holds_the_edit(&path) {
                lost.lock().unwrap().push(format!("{name} {style}: {line}"));
            }
        }
        sandbox.delete();
    });
    let lost = lost.into_inner().unwrap();
    let [finished, refused, back, open, ..] = results.all();
    let edits = finished + refused + back + open;
    println!("REPORT edit during the run: {edits}, refused {refused}, finished {finished}, went back {back}, open {open}, lost {}", lost.len());
    assert!(lost.is_empty(), "{lost:#?}");
}

#[test]
fn an_edit_of_the_cron_table_at_any_step_of_the_run_is_in_the_table_afterwards() {
    let (_, _, trace) = states();
    let results = Counts::<6>::new();
    let lost = Mutex::new(Vec::new());
    each(&all_steps(&trace), |&step| {
        let sandbox = Sandbox::new();
        let (child, line) = stop_at(sandbox.apply(), step).unwrap();
        let table = fs::read_to_string(&sandbox.cron).unwrap();
        fs::write(&sandbox.cron, table + "0 2 * * * USER EDIT\n").unwrap();
        results.add(code(&go_on(child)) as usize);
        assert_eq!(code(&finish(sandbox.recover())), 0);
        if !holds_the_edit(&sandbox.cron) {
            lost.lock().unwrap().push(line);
        }
        sandbox.delete();
    });
    let lost = lost.into_inner().unwrap();
    let [finished, refused, back, open, ..] = results.all();
    println!("REPORT edit of the cron table during the run: {}, refused {refused}, finished {finished}, went back {back}, open {open}, lost {}", trace.len(), lost.len());
    assert!(lost.is_empty(), "{lost:#?}");
}

#[test]
fn a_save_at_a_random_time_during_the_run_is_at_its_place_afterwards() {
    let longest = one_and_a_half_times_the_median_of(|| {
        let sandbox = Sandbox::new();
        let (child, _) = stop_at(sandbox.apply(), 1).unwrap();
        let start = Instant::now();
        go_on(child);
        let time = start.elapsed();
        sandbox.delete();
        time
    });
    let results = Counts::<6>::new();
    let numbers: Vec<u64> = (0..2000).collect();
    each(&numbers, |number| {
        let name = EDITED[*number as usize % EDITED.len()];
        let save = if number / 5 % 2 == 0 { save_in_place } else { save_by_rename };
        let sandbox = Sandbox::new();
        let (mut child, _) = stop_at(sandbox.apply(), 1).unwrap();
        drop(child.stdin.take());
        sleep(Duration::from_micros(number * 7919 % longest));
        let path = sandbox.home.join(name);
        let saved = save(&path).is_ok();
        let exit = code(&child.wait_with_output().unwrap());
        assert_eq!(code(&finish(sandbox.recover())), 0);
        if saved {
            assert!(holds_the_edit(&path), "{name} {number}");
            results.add(exit as usize);
        } else {
            results.add(5);
        }
        sandbox.delete();
    });
    let [finished, refused, back, open, _, no_file] = results.all();
    println!("REPORT save at a random time within {longest} microseconds: refused {refused}, finished {finished}, went back {back}, open {open}, the editor had no file to open {no_file}, lost 0");
}

#[test]
fn two_entries_that_name_one_place_are_refused_also_when_the_first_one_changes_nothing() {
    let sandbox = Sandbox::new();
    let before = sandbox.everything();
    let same = "managed\t0444\t.bashrc\told bashrc";
    let pairs = [
        (same, "managed\t0444\t.bashrc\tother bashrc", "/home/.bashrc"),
        (same, "remove\t.bashrc", "/home/.bashrc"),
        ("write\t0644\t.vimrc\tsame vimrc", "write\t0644\t.vimrc\tother vimrc", "/home/.vimrc"),
        ("remove\t.config/none", "managed\t0444\t.config/none\tnew", "/home/.config/none"),
        ("clone\t/remote\t.config", "managed\t0444\t.config\tnew", "/home/.config"),
        ("cron\told cron line", "cron\tother cron line", "the cron table"),
    ];
    for (first, second, name) in pairs {
        for list in [[first, second], [second, first]] {
            sandbox.list(&list);
            let output = finish(sandbox.apply());
            assert_eq!(code(&output), REFUSED, "{list:?}: {}", text(&output));
            assert_eq!(sandbox.everything(), before, "{list:?}");
        }
        sandbox.list(&[first, second]);
        let refusal = text(&finish(sandbox.apply()));
        assert!(refusal.contains("two changes name ") && refusal.trim_end().ends_with(name), "{refusal}");
    }
    println!("REPORT two entries for one place refused: {}", pairs.len());
    sandbox.delete();
}

#[test]
fn a_directory_or_a_program_that_is_not_absolute_is_refused_by_name() {
    let sandbox = Sandbox::new();
    let before = sandbox.everything();
    for (variable, value) in [("SAMPLE_HOME", "home"), ("SAMPLE_STATE", "state"), ("CRONTAB_PROGRAM", "./crontab")] {
        for mut command in [sandbox.apply(), sandbox.recover()] {
            command.current_dir(&sandbox.root).env(variable, value);
            let output = finish(command);
            assert_eq!(sandbox.everything(), before, "{variable}");
            if variable == "SAMPLE_STATE" || code(&output) != 0 {
                assert_eq!(code(&output), REFUSED, "{variable}: {}", text(&output));
                assert!(text(&output).contains(&format!("{value} is not an absolute path")), "{}", text(&output));
            }
        }
        let mut command = sandbox.apply();
        command.current_dir(&sandbox.root).env(variable, value);
        assert_eq!(code(&finish(command)), REFUSED, "{variable}");
    }
    println!("REPORT relative directories and programs refused: 3");
    sandbox.delete();
}

#[test]
fn a_program_that_does_not_exist_is_refused_before_any_file_is_written() {
    let sandbox = Sandbox::new();
    let before = sandbox.everything();
    sandbox.list(&["managed\t0444\t.bashrc\tnew bashrc", "run\texit 0\tvalue"]);
    let mut command = sandbox.apply();
    command.env("PATH", "/nowhere");
    let output = finish(command);
    assert_eq!(code(&output), REFUSED, "{}", text(&output));
    assert!(text(&output).contains("cannot run sh: program not found in PATH"), "{}", text(&output));
    assert_eq!(sandbox.everything(), before);
    println!("REPORT missing program refused: 1");
    sandbox.delete();
}

#[test]
fn a_file_or_a_directory_or_a_symlink_in_the_way_is_named_with_the_next_action_of_the_user() {
    let refused = |name: &str, prepare: fn(&Path)| {
        let sandbox = Sandbox::new();
        let path = sandbox.home.join(name);
        if path.is_dir() {
            fs::remove_dir_all(&path).unwrap();
        } else {
            fs::remove_file(&path).unwrap();
        }
        prepare(&path);
        let output = finish(sandbox.apply());
        assert_eq!(code(&output), REFUSED, "{}", text(&output));
        let refusal = text(&output).replace(&sandbox.root.display().to_string(), "ROOT");
        sandbox.delete();
        refusal
    };
    let file = refused(".config", |path| fs::write(path, "mine").unwrap());
    assert!(file.contains("ROOT/home/.config is a file, and a directory is needed there, move the file away and start the command again"), "{file}");
    let directory = refused(".bashrc", |path| fs::create_dir(path).unwrap());
    assert!(directory.contains("ROOT/home/.bashrc is a directory, and a file is needed there, move the directory away and start the command again"), "{directory}");
    let above = refused(".config", |path| symlink("/nowhere", path).unwrap());
    assert!(above.contains("ROOT/home/.config is a symlink, and a directory is needed there, move the symlink away and start the command again"), "{above}");
    let target = refused(".bashrc", |path| symlink("/nowhere", path).unwrap());
    assert!(target.contains("ROOT/home/.bashrc is a symlink, and a file is needed there, move the symlink away and start the command again"), "{target}");
    println!("REPORT something else in the way is named: 4");
}

#[test]
fn an_edit_at_any_step_of_the_recovery_is_at_its_place_afterwards() {
    let (_, _, trace) = states();
    let commit = commit_step(&trace);
    let first_flip = trace.iter().position(|line| line.contains(" exchange ")).unwrap() + 1;
    let cases = Counts::<2>::new();
    each(&edits_at(&[first_flip + 2, commit]), |(name, style, edit, killed)| {
        for step in 1.. {
            let sandbox = Sandbox::new();
            kill_at(sandbox.apply(), *killed).unwrap();
            let Some((child, line)) = stop_at(sandbox.recover(), step) else {
                return sandbox.delete();
            };
            let path = sandbox.home.join(name);
            edit(&path);
            let edited = path.exists();
            if code(&go_on(child)) == STOPPED {
                cases.add(1);
            }
            assert_eq!(code(&finish(sandbox.recover())), 0);
            if edited {
                assert!(holds_the_edit(&path), "{name} {style}: {line}");
                cases.add(0);
            }
            sandbox.delete();
        }
    });
    let [edited, opened] = cases.all();
    println!("REPORT edit during the recovery: {edited}, every edit is at its place, second recovery needed {opened}");
}

#[test]
fn a_write_through_a_handle_that_was_open_before_the_run_is_lost_only_after_the_last_check() {
    let (_, _, trace) = states();
    let results = Counts::<3>::new();
    let mut cases = Vec::new();
    for name in [".bashrc", ".local/bin/gone", ".local/bin/morning"] {
        let last_check = trace.iter().position(|line| line.contains("check the old file") && line.ends_with(name)).unwrap() + 1;
        let hidden = format!("/.{}{HIDDEN}", name.rsplit('/').next().unwrap());
        let removal = trace.iter().rposition(|line| line.contains(" remove ") && line.contains(&hidden)).unwrap() + 1;
        cases.extend((1..=trace.len()).map(|step| (name, step, last_check, removal)));
    }
    each(&cases, |&(name, step, last_check, removal)| {
        let sandbox = Sandbox::new();
        let path = sandbox.home.join(name);
        let permissions = fs::metadata(&path).unwrap().permissions();
        fs::set_permissions(&path, Permissions::from_mode(0o644)).unwrap();
        let mut handle = fs::OpenOptions::new().append(true).open(&path).unwrap();
        fs::set_permissions(&path, permissions).unwrap();
        let (child, line) = stop_at(sandbox.apply(), step).unwrap();
        handle.write_all(b" USER EDIT").unwrap();
        drop(handle);
        go_on(child);
        assert_eq!(code(&finish(sandbox.recover())), 0);
        let found = if holds_the_edit(&path) {
            0
        } else if somewhere_holds_the_edit(&sandbox) {
            1
        } else {
            2
        };
        let wanted = if step <= last_check {
            0
        } else if step < removal {
            1
        } else {
            2
        };
        assert_eq!(found, wanted, "{name}: {line}");
        results.add(found);
        sandbox.delete();
    });
    println!("REPORT write through an old handle, at its place, in the hidden file, lost after the removal of the old file: {:?}", results.all());
}

#[test]
fn a_symlink_that_appears_during_the_run_never_leads_outside_the_home_directory() {
    let (before, after, trace) = states();
    let results = Counts::<7>::new();
    let mut cases = Vec::new();
    for directory in [".local/bin", ".local", ".config"] {
        cases.extend((1..=trace.len()).map(|step| (directory, step)));
    }
    each(&cases, |&(directory, step)| {
        let sandbox = Sandbox::new();
        let outside = sandbox.root.join("outside");
        for name in ["morning", "gone", "bin/morning", "bin/gone"] {
            put(&outside.join(name), 0o644, "outside");
        }
        let untouched = snapshot(&outside);
        let (child, line) = stop_at(sandbox.apply(), step).unwrap();
        let path = sandbox.home.join(directory);
        let aside = sandbox.root.join("aside");
        fs::rename(&path, &aside).unwrap();
        symlink(&outside, &path).unwrap();
        results.add(code(&go_on(child)) as usize);
        assert_eq!(snapshot(&outside), untouched, "{directory} {line}");
        if code(&finish(sandbox.recover())) == STOPPED {
            results.add(6);
        }
        assert_eq!(snapshot(&outside), untouched, "{directory} {line}");
        fs::remove_file(&path).unwrap();
        fs::rename(&aside, &path).unwrap();
        let output = finish(sandbox.recover());
        assert_eq!(code(&output), 0, "{directory} {line}: {}", text(&output));
        let found = sandbox.everything();
        assert!(found == before || found == after, "{directory} {line} {found:?}");
        sandbox.delete();
    });
    let [finished, _, back, open, _, _, blocked] = results.all();
    println!("REPORT symlink during the run: finished {finished}, went back at once {back}, open {open}, blocked until the link is gone {blocked}");
}

#[test]
fn a_name_that_leaves_the_home_directory_is_refused() {
    let sandbox = Sandbox::new();
    let before = sandbox.everything();
    for name in ["../outside", "/etc/outside", "a/../../outside", ""] {
        for line in [format!("write\t0444\t{name}\tcontent"), format!("managed\t0444\t{name}\tcontent"), format!("remove\t{name}"), format!("clone\tremote\t{name}")] {
            sandbox.list(&[&line]);
            let output = finish(sandbox.apply());
            assert_eq!(code(&output), REFUSED, "{line}: {}", text(&output));
            assert!(text(&output).contains("does not name a file below"), "{line}: {}", text(&output));
            assert_eq!(sandbox.everything(), before);
        }
    }
    println!("REPORT names outside the root refused: 4 names in 4 kinds");
    sandbox.delete();
}

#[test]
fn a_directory_that_becomes_read_only_during_the_run_ends_in_the_state_before_or_after() {
    let (before, after, trace) = states();
    let results = Counts::<6>::new();
    let mut cases = Vec::new();
    for directory in [".local/bin", ".config", ""] {
        cases.extend((1..=trace.len()).map(|step| (directory, step)));
    }
    each(&cases, |&(directory, step)| {
        let sandbox = Sandbox::new();
        let (child, line) = stop_at(sandbox.apply(), step).unwrap();
        let path = sandbox.home.join(directory);
        let mode = fs::metadata(&path).unwrap().permissions();
        fs::set_permissions(&path, Permissions::from_mode(0o555)).unwrap();
        results.add(code(&go_on(child)) as usize);
        fs::set_permissions(&path, mode).unwrap();
        let output = finish(sandbox.recover());
        assert_eq!(code(&output), 0, "{line}: {}", text(&output));
        let found = sandbox.everything();
        assert!(found == before || found == after, "{directory} {line} {found:?}");
        sandbox.delete();
    });
    let [finished, _, back, open, ..] = results.all();
    println!("REPORT read only directory: finished {finished}, went back at once {back}, went back at the next start {open}");
}

#[test]
fn a_second_run_is_refused_while_the_first_one_works() {
    let (_, after, trace) = states();
    each(&all_steps(&trace), |&step| {
        let sandbox = Sandbox::new();
        let (child, _) = stop_at(sandbox.apply(), step).unwrap();
        let during = sandbox.everything();
        assert_eq!(code(&finish(sandbox.apply())), BUSY);
        assert_eq!(text(&finish(sandbox.command(&["warning"]))), "\n");
        assert_eq!(sandbox.everything(), during);
        assert_eq!(code(&go_on(child)), 0);
        assert_eq!(sandbox.everything(), after);
        sandbox.delete();
    });
    println!("REPORT second run refused: {}", trace.len());
}

#[test]
fn a_run_waits_for_the_short_lock_of_a_preview() {
    let sandbox = Sandbox::new();
    let lock = fs::File::create(sandbox.state.join("lock")).unwrap();
    lock.try_lock_shared().unwrap();
    let run = sandbox.apply().spawn().unwrap();
    sleep(Duration::from_millis(200));
    drop(lock);
    let output = run.wait_with_output().unwrap();
    assert_eq!(code(&output), 0, "{}", text(&output));
    sandbox.delete();
}

#[test]
fn previews_in_a_loop_never_stop_a_run_and_never_report_a_working_run_as_stopped() {
    let sandbox = Sandbox::new();
    let working = AtomicBool::new(true);
    let previews = Counts::<1>::new();
    let wrong = Mutex::new(Vec::new());
    std::thread::scope(|scope| {
        for _ in 0..3 {
            scope.spawn(|| {
                while working.load(Ordering::SeqCst) {
                    let shown = text(&finish(sandbox.command(&["warning"])));
                    previews.add(0);
                    if shown != "\n" {
                        wrong.lock().unwrap().push(shown);
                    }
                }
            });
        }
        for number in 0..400 {
            sandbox.list(&[&format!("managed\t0444\t.bashrc\tbashrc {number}")]);
            let output = finish(sandbox.apply());
            if code(&output) != 0 {
                wrong.lock().unwrap().push(text(&output));
            }
        }
        working.store(false, Ordering::SeqCst);
    });
    let wrong = wrong.into_inner().unwrap();
    println!("REPORT runs with previews in a loop: 400 runs, {:?} previews, wrong {}", previews.all(), wrong.len());
    assert!(wrong.is_empty(), "{wrong:#?}");
    sandbox.delete();
}

#[test]
fn a_symlink_at_the_target_or_in_a_directory_above_it_is_refused_before_any_change() {
    for link in [".bashrc", ".config"] {
        let sandbox = Sandbox::new();
        let path = sandbox.home.join(link);
        let real = sandbox.root.join("real");
        fs::rename(&path, &real).unwrap();
        symlink(&real, &path).unwrap();
        let output = finish(sandbox.apply());
        assert_eq!(code(&output), REFUSED, "{link}: {}", text(&output));
        assert_eq!(fs::read_to_string(sandbox.home.join(".local/bin/gone")).unwrap(), "old gone");
        assert!(!sandbox.state.join("run.stage").exists());
        sandbox.delete();
    }
    println!("REPORT symlinks refused: 2");
}

#[test]
fn a_damaged_log_stops_the_recovery_and_changes_nothing() {
    let trace = states().2;
    let killed = || {
        let sandbox = Sandbox::new();
        kill_at(sandbox.apply(), commit_step(&trace)).unwrap();
        sandbox
    };
    let sandbox = killed();
    let whole = fs::read(sandbox.state.join("run.swap")).unwrap();
    sandbox.delete();
    let lengths: Vec<usize> = (0..whole.len()).collect();
    each(&lengths, |&length| {
        if length % 100 > 0 {
            return;
        }
        let sandbox = killed();
        let log = sandbox.state.join("run.swap");
        let whole = fs::read(&log).unwrap();
        for length in length..(length + 100).min(whole.len()) {
            fs::write(&log, &whole[..length]).unwrap();
            let before = sandbox.everything();
            assert_eq!(code(&finish(sandbox.recover())), REFUSED, "length {length}");
            assert_eq!(sandbox.everything(), before);
        }
        sandbox.delete();
    });
    println!("REPORT cut log refused: {}", whole.len());
    let sandbox = killed();
    let log = sandbox.state.join("run.swap");
    let whole = fs::read_to_string(&log).unwrap();
    for (old, new, said) in [
        ("\"version\":1", "\"version\":2", "another version of sample-tool wrote"),
        (".bashrc", "../bashrc", "does not name a file below"),
        ("\"run\"", "\"runs\"", "is damaged. Compare each file"),
    ] {
        fs::write(&log, whole.replacen(old, new, 1)).unwrap();
        let before = sandbox.everything();
        let output = finish(sandbox.recover());
        assert_eq!(code(&output), REFUSED);
        assert!(text(&output).contains(said), "{}", text(&output));
        assert_eq!(sandbox.everything(), before);
    }
    println!("REPORT log of another version, with a path outside and with an unknown key refused: 3");
    sandbox.delete();
}

#[test]
fn every_sync_happens_before_the_step_that_depends_on_it() {
    let (_, _, trace) = states();
    let position = |part: &str| trace.iter().position(|line| line.contains(part)).unwrap_or_else(|| panic!("{part}"));
    let named = |name: &str| trace.iter().position(|line| line.ends_with(name)).unwrap();
    let directory_syncs = |from: usize, to: usize| trace[from..to].iter().filter(|line| line.contains("sync directory")).count();
    let (stage, swap, done) = (named("/run.stage"), named("/run.swap"), named("/run.done"));
    assert!(position("sync file") < stage);
    assert_eq!(directory_syncs(stage + 1, stage + 2), 1);
    assert_eq!(position("create directory"), stage + 2);
    let staged = trace[..swap].iter().rposition(|line| line.contains("sync file")).unwrap();
    let changed = directory_syncs(staged, swap);
    assert!(changed >= 6, "{changed}");
    assert_eq!(directory_syncs(swap + 1, swap + 2), 1);
    assert_eq!(position(" exchange "), swap + 2);
    let flips: Vec<usize> = (swap + 1..done).filter(|number| trace[*number].contains(" exchange ") || trace[*number].contains(" rename ")).collect();
    assert_eq!(flips.len(), 6);
    assert!(directory_syncs(flips[5], done) >= 6);
    assert_eq!(directory_syncs(done + 1, done + 2), 1);
    println!("REPORT order of syncs holds, {} syncs", trace.iter().filter(|line| line.contains(" sync ")).count());
}

fn with_a_clone() -> Sandbox {
    let sandbox = Sandbox::new();
    let remote = sandbox.root.join("remote");
    put(&remote.join("deep/file"), 0o644, "cloned");
    sandbox.git(&remote, &["init", "--quiet", "--initial-branch", "main"]);
    sandbox.git(&remote, &["add", "."]);
    sandbox.git(&remote, &["commit", "--quiet", "--message", "one"]);
    let list = fs::read_to_string(sandbox.root.join("list")).unwrap();
    sandbox.list(&[&list, &format!("clone\t{}\tcode/copy", remote.display())]);
    sandbox
}

fn without_the_clone(mut found: Snapshot) -> Snapshot {
    found.retain(|name, _| !name.starts_with("code"));
    found
}

#[test]
fn a_kill_or_an_error_at_each_step_with_a_clone_keeps_a_whole_clone_or_none() {
    let sandbox = with_a_clone();
    let before = sandbox.everything();
    let trace = steps(sandbox.apply());
    let after = sandbox.everything();
    assert_eq!(after["code/copy/deep/file"].1, "cloned");
    sandbox.delete();
    let commit = commit_step(&trace);
    let mut cases: Vec<(usize, bool)> = all_steps(&trace).into_iter().map(|step| (step, true)).collect();
    cases.extend(all_steps(&trace).into_iter().map(|step| (step, false)));
    let results = Counts::<3>::new();
    each(&cases, |&(step, kill)| {
        let sandbox = with_a_clone();
        if kill {
            kill_at(sandbox.apply(), step).unwrap();
        } else {
            finish({
                let mut command = sandbox.apply();
                command.env("FAIL_AT", step.to_string());
                command
            });
        }
        let output = finish(sandbox.recover());
        let at = &trace[step - 1];
        assert_eq!(code(&output), 0, "{at}: {}", text(&output));
        let found = sandbox.everything();
        if step > commit {
            assert_eq!(found, after, "{at}");
            results.add(2);
        } else if found == before {
            results.add(0);
        } else {
            assert_eq!(found["code/copy/deep/file"].1, "cloned", "{at}");
            assert_eq!(without_the_clone(found.clone()), before, "{at}");
            assert!(!found.keys().any(|name| name.contains(HIDDEN)), "{at}: {found:?}");
            results.add(1);
        }
        assert_eq!(code(&finish(sandbox.apply())), 0, "{at}");
        assert_eq!(sandbox.everything(), after, "{at}");
        sandbox.delete();
    });
    println!("REPORT kill and error with a clone, before without a clone, before with a whole clone, after: {:?}", results.all());
}

#[test]
fn a_directory_that_appears_at_the_place_of_a_clone_is_never_replaced() {
    let sandbox = with_a_clone();
    let trace = steps(sandbox.apply());
    sandbox.delete();
    let cases = Counts::<1>::new();
    each(&all_steps(&trace), |&step| {
        let sandbox = with_a_clone();
        let (child, line) = stop_at(sandbox.apply(), step).unwrap();
        let path = sandbox.home.join("code/copy");
        if !path.exists() {
            put(&path.join("mine"), 0o644, "USER EDIT");
            cases.add(0);
        }
        let mine = path.join("mine").exists();
        go_on(child);
        assert_eq!(code(&finish(sandbox.recover())), 0, "{line}");
        assert_eq!(holds_the_edit(&path.join("mine")), mine, "{line}");
        sandbox.delete();
    });
    println!("REPORT directory at the place of a clone: {:?}, lost 0", cases.all());
}

#[test]
fn a_symlink_that_appears_during_a_clone_never_leads_outside_the_home_directory() {
    let sandbox = with_a_clone();
    let trace = steps(sandbox.apply());
    sandbox.delete();
    let first = trace.iter().position(|line| line.ends_with("/home/code")).unwrap() + 2;
    let last = trace.iter().position(|line| line.contains(" rename ") && line.ends_with("/code/copy")).unwrap() + 1;
    for step in first..=last {
        let sandbox = with_a_clone();
        let outside = sandbox.root.join("outside");
        fs::create_dir(&outside).unwrap();
        let (child, line) = stop_at(sandbox.apply(), step).unwrap();
        let path = sandbox.home.join("code");
        fs::rename(&path, sandbox.root.join("aside")).unwrap();
        symlink(&outside, &path).unwrap();
        assert_ne!(code(&go_on(child)), 0);
        assert!(snapshot(&outside).is_empty(), "{line}");
        sandbox.delete();
    }
    println!("REPORT symlink during a clone: {}", last + 1 - first);
}

#[test]
fn a_program_that_has_no_undo_starts_after_the_commit_and_its_secret_is_never_shown_or_stored() {
    let sandbox = Sandbox::new();
    let list = fs::read_to_string(sandbox.root.join("list")).unwrap();
    let script = "test -e \"$SAMPLE_STATE/run.done\" || printf %s \"$SECRET\" > \"$SAMPLE_HOME/said\"";
    sandbox.list(&[&list, &format!("run\t{script}\thidden value")]);
    let trace = steps(sandbox.apply());
    assert!(trace.last().unwrap().ends_with("start sh"));
    assert_eq!(fs::read_to_string(sandbox.home.join("said")).unwrap(), "hidden value");
    sandbox.delete();
    each(&all_steps(&trace), |&step| {
        let sandbox = Sandbox::new();
        let list = fs::read_to_string(sandbox.root.join("list")).unwrap();
        sandbox.list(&[&list, "run\texit 3\thidden value"]);
        let (child, _) = stop_at(sandbox.apply(), step).unwrap();
        let during = format!("{:?}", snapshot(&sandbox.state));
        let output = go_on(child);
        assert_eq!(code(&output), NOT_SENT, "{}", text(&output));
        for shown in [during, text(&output), format!("{:?}", sandbox.everything())] {
            assert!(!shown.contains("hidden value"), "{shown}");
        }
        assert!(text(&output).contains("the files are written and start sh -c \"exit 3\", with the variables SECRET failed, start the command again: sh ended with exit status: 3"), "{}", text(&output));
        sandbox.delete();
    });
    println!("REPORT a secret is in no file and in no output at {} steps", trace.len());
}
