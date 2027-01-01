// Copyright 2026 Alexandre Mahdhaoui
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

use crate::controller::{ArchiveControllerImpl, ArchiveMethods, ArchivePorts, ControllerError};
use crate::types::archive_ports::ArchiveChanges;
use crate::types::run::{ReadFile, WriteFile};
use crate::types::start::Start;

const FIRST_BOARD: &str = "first.txt";
const MODE: u32 = 0o644;

impl ArchiveMethods for ArchiveControllerImpl {
    fn save(&self, ports: &ArchivePorts, input: Start, changes: &mut ArchiveChanges) -> Result<(), ControllerError> {
        if input.rows.iter().all(String::is_empty) {
            return Err(ControllerError::board_is_too_small());
        }

        let path = FIRST_BOARD.to_string();
        let known = ports.reads.read_file_in_board_dir(ReadFile { path: path.clone() })?;

        changes.announce(format!("Save the {}", input.title));
        changes.write_file_in_board_dir(WriteFile {
            path,
            mode: MODE,
            content: input.rows.iter().flat_map(|row| [row.as_str(), "\n"]).collect::<String>().into_bytes(),
            known,
        });

        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use std::path::PathBuf;
    use std::sync::Arc;

    use super::*;
    use crate::controller::{ArchiveController, ArchiveControllerPorts, ArchiveControllerWithPorts};
    use crate::port::archive_reads::MockArchiveReads;
    use crate::types::archive_ports::ArchiveSettings;
    use crate::types::run::Change;

    fn saved(rows: &[&str]) -> Result<Vec<Change>, ControllerError> {
        let mut reads = MockArchiveReads::new();
        reads.expect_read_file_in_board_dir().returning(|_| Ok(None));

        let mut changes = ArchiveChanges::new(&ArchiveSettings {
            board_dir: PathBuf::from("/boards"),
        });
        let input = Start {
            rows: rows.iter().map(ToString::to_string).collect(),
            title: "first board".to_string(),
        };

        ArchiveControllerWithPorts::new(ArchiveControllerPorts { reads: Arc::new(reads) })
            .save(input, &mut changes)
            .map(|()| changes.into_list())
    }

    #[test]
    fn a_board_without_a_cell_is_refused() {
        assert!(saved(&[]).is_err());
        assert!(saved(&[""]).is_err());
    }

    #[test]
    fn each_row_becomes_one_line_of_the_file() {
        let changes = saved(&["@.", ".."]).unwrap();

        assert_eq!(changes[0], Change::Announcement("Save the first board".to_string()));
        assert!(matches!(&changes[1], Change::WriteFile(change) if change.request.content == b"@.\n..\n"));
    }
}
