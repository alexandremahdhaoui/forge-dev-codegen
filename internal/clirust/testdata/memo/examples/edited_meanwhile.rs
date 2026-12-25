#![allow(clippy::disallowed_macros, clippy::disallowed_methods, clippy::disallowed_types)]

use std::io::Write;
use std::path::PathBuf;
use std::sync::Arc;

use memo::adapter::run_system::RunSystem;
use memo::adapter::write_reads_system::WriteReadsSystem;
use memo::controller::changes_run::StateControllerImpl;
use memo::controller::{WriteControllerPorts, WriteControllerWithPorts, WriteSaveChangesImpl};
use memo::driver::cli::changes::ChangesDriver;
use memo::driver::cli::screen::Screen;
use memo::port::failure::ReadError;
use memo::port::write_reads::WriteReads;
use memo::types::draft::Draft;
use memo::types::mood::Mood;
use memo::types::run::{FileContent, ReadFile};
use memo::types::write_ports::WriteSettings;

struct EditedAfterTheRead {
    reads: WriteReadsSystem,
    memo_dir: PathBuf,
    edited: String,
}

impl WriteReads for EditedAfterTheRead {
    fn read_file_in_memo_dir(&self, request: ReadFile) -> Result<Option<FileContent>, ReadError> {
        let path = request.path.clone();
        let read = self.reads.read_file_in_memo_dir(request);

        if path == self.edited {
            std::fs::OpenOptions::new()
                .create(true)
                .append(true)
                .open(self.memo_dir.join(path))
                .and_then(|mut file| file.write_all(b"written by another program\n"))
                .unwrap();
        }

        read
    }
}

fn main() {
    let words: Vec<String> = std::env::args().skip(1).collect();
    let memo_dir = std::path::absolute("memos").unwrap();
    let settings = WriteSettings {
        memo_dir: memo_dir.clone(),
    };

    let reads = Arc::new(EditedAfterTheRead {
        reads: WriteReadsSystem::new(settings.clone()),
        memo_dir,
        edited: words[1].clone(),
    });

    let run = Arc::new(RunSystem::new(std::path::absolute("state").unwrap()));
    let controller = Arc::new(WriteControllerWithPorts::new(WriteControllerPorts { reads }));

    let driver = ChangesDriver::new(
        Arc::new(WriteSaveChangesImpl::new(controller, run.clone(), settings)),
        Arc::new(StateControllerImpl::new(run)),
        Screen::new(None),
    );

    let input = Draft {
        api_token: "token".to_string(),
        mood: Mood::Calm,
        tags: Vec::new(),
        text: "buy bread".to_string(),
        title: "today".to_string(),
    };

    let done = match words[0].as_str() {
        "preview" => driver.preview(&input),
        _ => driver.perform(&input, true),
    };

    if let Err(error) = done {
        eprintln!("{error}");
        std::process::exit(1);
    }
}
