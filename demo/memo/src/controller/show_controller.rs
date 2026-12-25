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

use crate::controller::{ControllerError, ShowControllerImpl, ShowMethods, ShowReadOnlyPorts};
use crate::types::memo::Memo;
use crate::types::run::ReadFile;
use crate::types::title::Title;

impl ShowMethods for ShowControllerImpl {
    fn find(&self, ports: &ShowReadOnlyPorts, input: Title) -> Result<Memo, ControllerError> {
        let path = format!("{}.txt", input.title);

        if let Some(file) = ports.reads.read_file_in_memo_dir(ReadFile { path })? {
            return Ok(Memo {
                id: input.title,
                text: String::from_utf8_lossy(&file.content).into_owned(),
            });
        }

        ports
            .memo_store
            .get(&input.title)?
            .ok_or_else(|| ControllerError::memo_is_unknown(&input.title))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::port::memo_store::MockMemoStore;
    use crate::port::memo_store_read_only::MemoStoreReadOnly;
    use crate::port::show_reads::MockShowReads;
    use crate::types::run::FileContent;

    #[test]
    fn a_memo_of_the_directory_wins_over_a_memo_of_the_server() {
        let mut reads = MockShowReads::new();
        reads
            .expect_read_file_in_memo_dir()
            .withf(|request| request.path == "today.txt")
            .returning(|_| {
                Ok(Some(FileContent {
                    mode: 0o600,
                    content: b"from the directory".to_vec(),
                }))
            });
        let memo_store = MockMemoStore::new();
        let ports = ShowReadOnlyPorts {
            reads: &reads,
            memo_store: MemoStoreReadOnly::new(&memo_store),
        };
        let input = Title {
            title: "today".to_string(),
        };

        assert_eq!(ShowControllerImpl.find(&ports, input).unwrap().text, "from the directory");
    }
}
