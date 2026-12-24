mod support;

use std::fs;
use std::io::Write;
use std::path::Path;
use std::process::Command;
use std::time::{Duration, Instant};
use support::*;

type Fill = fn(&Path);

fn mount(path: &Path) {
    fs::create_dir_all(path).unwrap();
    let options = ["-t", "tmpfs", "-o", "size=256k,nr_inodes=60", "tmpfs"];
    assert!(Command::new("mount").args(options).arg(path).status().unwrap().success());
}

fn unmount(path: &Path) {
    let deadline = Instant::now() + Duration::from_secs(20);
    while !Command::new("umount").arg(path).status().unwrap().success() {
        assert!(Instant::now() < deadline, "a program still uses {}", path.display());
        std::thread::sleep(Duration::from_millis(5));
    }
}

fn fill_bytes(directory: &Path) {
    let mut file = fs::File::create(directory.join("filler")).unwrap();
    while file.write_all(&[b'x'; 4096]).is_ok() {}
}

fn fill_names(directory: &Path) {
    fs::create_dir(directory.join("filler")).unwrap();
    let mut number = 0;
    while fs::File::create(directory.join(format!("filler/{number}"))).is_ok() {
        number += 1;
    }
}

fn empty(directory: &Path) {
    let filler = directory.join("filler");
    if filler.is_dir() {
        fs::remove_dir_all(filler).unwrap();
    } else {
        fs::remove_file(filler).unwrap();
    }
}

#[test]
#[ignore = "needs unshare with a user namespace and a mount namespace"]
fn a_disk_that_fills_up_at_any_step_ends_in_the_state_before_or_after() {
    let (before, after, trace) = states();
    let mut cases = Vec::new();
    for (kind, fill) in [("bytes", fill_bytes as Fill), ("names", fill_names)] {
        for place in ["home", "state"] {
            cases.extend((1..=trace.len()).map(|step| (kind, fill, place, step)));
        }
    }
    let results = Counts::<6>::new();
    each(&cases, |&(kind, fill, place, step)| {
        let root = Sandbox::next_root();
        mount(&root.join("home"));
        mount(&root.join("state"));
        let sandbox = Sandbox::at(root);
        let full = sandbox.root.join(place);
        let (child, line) = stop_at(sandbox.apply(), step).unwrap();
        fill(&full);
        let output = go_on(child);
        let mut found = sandbox.everything();
        found.retain(|name, _| !name.contains("filler"));
        let settled = found == before || found == after;
        assert!(settled, "{kind} {place} {line} {} {found:?}", text(&output));
        results.add(code(&output) as usize);
        empty(&full);
        assert_eq!(code(&finish(sandbox.recover())), 0);
        unmount(&sandbox.home);
        unmount(&sandbox.state);
        sandbox.delete();
    });
    let [finished, _, back, open, ..] = results.all();
    println!("REPORT full disk: {} cases, finished {finished}, went back at once {back}, needs the next start {open}", cases.len());
}
