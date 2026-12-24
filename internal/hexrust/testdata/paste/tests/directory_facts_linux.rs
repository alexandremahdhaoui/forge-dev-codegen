#![cfg(target_os = "linux")]
#![allow(clippy::disallowed_methods, clippy::disallowed_types)]

use std::error::Error;

use paste::adapter::directory_facts_linux::{self, DirectoryFactsLinuxConfig};
use paste::port::directory_facts::DirectoryFacts;

fn facts() -> impl DirectoryFacts {
    directory_facts_linux::new(DirectoryFactsLinuxConfig { root: "/proc".to_string() }).unwrap()
}

#[test]
fn a_path_with_a_parent_step_resolves_below_the_configured_root() {
    assert_eq!(facts().canonical("sys/../version").unwrap(), "/proc/version");
}

#[test]
fn a_missing_path_names_the_function_the_path_and_the_cause() {
    let error = facts().entry_count("no-such-entry").unwrap_err();
    let cause = error.source().unwrap();

    assert_eq!(error.to_string(), "calling \"entry_count\" on the directory_facts port");
    assert_eq!(cause.to_string(), "listing /proc/no-such-entry");
    assert!(cause.source().unwrap().to_string().contains("No such file"));
}
