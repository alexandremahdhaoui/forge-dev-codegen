#![allow(clippy::pedantic)]
#[allow(dead_code)]
#[path = "support/sandbox.rs"]
mod sandbox;

use sample_crate::interrupted::adapter::sample_reads_system::SampleReadsSystem;
use sample_crate::interrupted::port::sample_reads::SampleReads;
use sample_crate::interrupted::types::resource::Resource;
use sample_crate::interrupted::types::run::{NamedFile, ReadTypedDocuments};
use sample_crate::interrupted::types::sample_ports::SampleSettings;
use sample_crate::steps;

const PROFILE: &str = "kind: Profile\nmetadata:\n  name: laptop\nrefs: []\n";

fn reads(sandbox: &sandbox::Sandbox) -> SampleReadsSystem {
    std::fs::create_dir_all(sandbox.path("directory/deep")).expect("creating the directory");
    SampleReadsSystem::new(SampleSettings {
        directory: sandbox.path("directory"),
    })
}

fn every_file() -> ReadTypedDocuments {
    ReadTypedDocuments { path: String::new() }
}

fn write_a_thousand_files(sandbox: &sandbox::Sandbox) {
    for number in 0..1000 {
        let text = PROFILE.replace("laptop", &format!("laptop-{number}"));
        std::fs::write(sandbox.path(&format!("directory/{number:04}.yaml")), text).expect("writing a file");
    }
}

#[test]
fn a_thousand_files_arrive_in_the_order_of_their_paths() {
    let sandbox = sandbox::Sandbox::new();
    let reads = reads(&sandbox);
    write_a_thousand_files(&sandbox);

    let documents = reads.read_typed_documents_in_directory(every_file()).expect("reading the files");

    assert_eq!(documents.len(), 1000);
    for (number, held) in documents.iter().enumerate() {
        assert_eq!(held.path, format!("{number:04}.yaml"));
        let Resource::Profile(profile) = &held.document else {
            panic!("{} is no profile", held.path);
        };
        assert_eq!(profile.metadata.name, format!("laptop-{number}"));
    }
}

fn file(path: &str, content: &[u8]) -> NamedFile {
    NamedFile {
        path: path.to_string(),
        mode: 0o644,
        content: content.to_vec(),
    }
}

#[test]
fn files_that_are_not_on_the_disk_give_the_same_documents_as_the_directory() {
    let sandbox = sandbox::Sandbox::new();
    let reads = reads(&sandbox);
    let files: Vec<NamedFile> = ["deep-one.yaml", "deep/two.yml", "a.yaml", "deep/notes.txt"]
        .iter()
        .map(|name| file(name, PROFILE.as_bytes()))
        .collect();
    for file in &files {
        std::fs::write(sandbox.path("directory").join(&file.path), &file.content).expect("writing a file");
    }

    let on_the_disk = reads.read_typed_documents_in_directory(every_file()).expect("reading the directory");
    let documents = reads.read_typed_documents_of(files).expect("reading the files");

    assert_eq!(documents, on_the_disk);
    let paths: Vec<&str> = documents.iter().map(|document| document.path.as_str()).collect();
    assert_eq!(paths, ["a.yaml", "deep/two.yml", "deep-one.yaml"]);
    assert_eq!(reads.read_typed_documents_of(Vec::new()).expect("reading no file"), Vec::new());
}

#[test]
fn a_refusal_of_files_that_are_not_on_the_disk_names_their_own_paths() {
    let sandbox = sandbox::Sandbox::new();
    let reads = reads(&sandbox);
    let wrong_type = "kind: Server\nmetadata:\n  name: web\nport: 9223372036854775808\n";

    for (files, want) in [
        (
            vec![file("private/resources/git.yaml", b"kind: Profil\n"), file("private/b.yaml", b"kind: \xff\n")],
            "invalid resource files:\nprivate/b.yaml:1:7: the text is not written in UTF-8, save the file in UTF-8\nprivate/resources/git.yaml:1:7: unknown kind \"Profil\"",
        ),
        (vec![file("private/web.yaml", wrong_type.as_bytes())], "invalid resource files:\nprivate/web.yaml:4:7: the value"),
    ] {
        let refusal = reads.read_typed_documents_of(files).expect_err("the files were accepted").to_string();
        assert!(refusal.starts_with(want), "{refusal}");
    }
}

#[test]
fn each_document_of_a_file_brings_the_complete_text_of_the_file() {
    let sandbox = sandbox::Sandbox::new();
    let reads = reads(&sandbox);
    let text = format!("# at home\n{PROFILE}---\n{}", PROFILE.replace("laptop", "phone"));
    std::fs::write(sandbox.path("directory/devices.yaml"), &text).expect("writing a file");

    let documents = reads.read_typed_documents_in_directory(every_file()).expect("reading the file");

    let texts: Vec<&str> = documents.iter().map(|document| &*document.text).collect();
    assert_eq!(texts, [text.as_str(), text.as_str()]);
}

#[test]
fn only_an_adapter_that_answers_each_request_once_misses_a_later_change() {
    let sandbox = sandbox::Sandbox::new();
    let (each_time, once) = (reads(&sandbox), reads(&sandbox).that_answers_each_request_once());
    let place = sandbox.path("directory/deep/laptop.yaml");
    std::fs::write(&place, PROFILE).expect("writing a file");
    let deep = || ReadTypedDocuments { path: "deep".to_string() };
    let before = once.read_typed_documents_in_directory(deep()).expect("reading the file");

    std::fs::write(&place, PROFILE.replace("laptop", "phone")).expect("changing the file");

    let after = each_time.read_typed_documents_in_directory(deep()).expect("reading the changed file");
    assert_ne!(after, before);
    assert_eq!(once.read_typed_documents_in_directory(deep()), Ok(before));
    assert_eq!(once.read_typed_documents_in_directory(every_file()), Ok(after));
}

#[test]
fn every_wrong_file_of_a_thousand_is_named_in_one_refusal() {
    let sandbox = sandbox::Sandbox::new();
    let reads = reads(&sandbox);
    write_a_thousand_files(&sandbox);
    for number in [7, 990] {
        let path = sandbox.path(&format!("directory/{number:04}.yaml"));
        std::fs::write(path, PROFILE.replace("laptop", "8080")).expect("writing a wrong file");
    }

    let refusal = sandbox.chain(&reads.read_typed_documents_in_directory(every_file()).expect_err("the wrong files were accepted"));

    let message = "expected a string but found 8080, add quotes: \"8080\"";
    assert_eq!(
        refusal,
        format!(
            "invalid resource files:\nSANDBOX/directory/0007.yaml:3:9: {message}\nSANDBOX/directory/0990.yaml:3:9: {message}"
        )
    );
}

#[test]
fn an_open_bracket_is_refused_with_the_line_where_the_reader_noticed_it() {
    let sandbox = sandbox::Sandbox::new();
    let reads = reads(&sandbox);
    let text = "kind: Profile\nmetadata: { name: laptop\nrefs: [ }\n";
    std::fs::write(sandbox.path("directory/broken.yaml"), text).expect("writing a file");

    let refusal = sandbox.chain(&reads.read_typed_documents_in_directory(every_file()).expect_err("the broken file was accepted"));

    assert!(refusal.starts_with("invalid resource files:\nSANDBOX/directory/broken.yaml:3:"), "{refusal}");
}

#[test]
fn a_file_that_disappears_between_the_list_and_the_read_is_refused() {
    let sandbox = sandbox::Sandbox::new();
    let reads = reads(&sandbox);
    let place = sandbox.path("directory/deep/laptop.yaml");
    std::fs::write(&place, PROFILE).expect("writing a file");
    let wanted = format!("read {}", place.display());
    steps::act_before(move |step| {
        if step == wanted {
            std::fs::remove_file(&place).expect("removing the file");
        }
    });

    let refusal = sandbox.chain(&reads.read_typed_documents_in_directory(every_file()).expect_err("the lost file was accepted"));

    assert_eq!(
        refusal,
        "SANDBOX/directory/deep/laptop.yaml disappeared while the command read the directory, start the command again"
    );
}

#[test]
fn a_directory_that_disappears_between_two_lists_is_refused() {
    let sandbox = sandbox::Sandbox::new();
    let reads = reads(&sandbox);
    let place = sandbox.path("directory/deep");
    let wanted = format!("list {}", place.display());
    steps::act_before(move |step| {
        if step == wanted {
            std::fs::remove_dir(&place).expect("removing the directory");
        }
    });

    let refusal = sandbox.chain(&reads.read_typed_documents_in_directory(every_file()).expect_err("the lost directory was accepted"));

    assert_eq!(
        refusal,
        "SANDBOX/directory/deep disappeared while the command read the directory, start the command again"
    );
}

#[test]
fn a_file_that_becomes_a_symlink_after_the_list_is_refused() {
    let sandbox = sandbox::Sandbox::new();
    let reads = reads(&sandbox);
    let (place, secret) = (sandbox.path("directory/laptop.yaml"), sandbox.path("secret.yaml"));
    std::fs::write(&place, PROFILE).expect("writing a file");
    std::fs::write(&secret, PROFILE).expect("writing the secret");
    let wanted = format!("read {}", place.display());
    steps::act_before(move |step| {
        if step == wanted {
            std::fs::remove_file(&place).expect("removing the file");
            std::os::unix::fs::symlink(&secret, &place).expect("creating the symlink");
        }
    });

    let refusal = sandbox.chain(&reads.read_typed_documents_in_directory(every_file()).expect_err("the symlink was accepted"));

    assert_eq!(
        refusal,
        "SANDBOX/directory/laptop.yaml is a symlink, and a file is needed there, move the symlink away and start the command again"
    );
}
