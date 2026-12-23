use crate::cli::controller::command_error::CommandError;
use crate::cli::controller::show_impl::ShowControllerImpl;
use crate::cli::controller::show_port::ShowController;
use crate::cli::types::input::ShowInput;
use crate::cli::types::run::ReadFile;

impl ShowController for ShowControllerImpl {
    fn run(&self, input: &ShowInput) -> Result<String, CommandError> {
        let path = format!("{}.txt", input.title);

        if let Some(file) = self.reads.read_file_in_memo_dir(ReadFile { path })? {
            return String::from_utf8(file.content)
                .map_err(|source| CommandError::failed(format!("reading the memo {:?}", input.title), source));
        }

        self.memo_store
            .get(&input.title)
            .map_err(|source| CommandError::failed("reading the memo of the server", source))?
            .map(|memo| memo.text)
            .ok_or_else(|| CommandError::refused(format!("no memo has the title {:?}", input.title)))
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;

    use super::*;
    use crate::cli::controller::show_impl::ShowControllerPorts;
    use crate::cli::port::show_reads::MockShowReads;
    use crate::cli::types::run::FileContent;
    use crate::port::memo_store::MockMemoStore;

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
        let controller = ShowControllerImpl::new(ShowControllerPorts {
            reads: Arc::new(reads),
            memo_store: Arc::new(MockMemoStore::new()),
        });
        let input = ShowInput {
            title: "today".to_string(),
        };

        assert_eq!(controller.run(&input).unwrap(), "from the directory");
    }
}
