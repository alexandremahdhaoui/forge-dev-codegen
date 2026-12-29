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

use crate::controller::{ControllerError, LibraryControllerImpl, LibraryMethods, LibraryReadOnlyPorts};
use crate::types::medium::Medium;
use crate::types::place::Place;
use crate::types::run::ReadTypedDocuments;

impl LibraryMethods for LibraryControllerImpl {
    fn find_first(&self, ports: &LibraryReadOnlyPorts) -> Result<Medium, ControllerError> {
        let mut media = self.list_media(ports, Place { path: String::new() })?;

        Ok(media.remove(0))
    }

    fn list_media(&self, ports: &LibraryReadOnlyPorts, input: Place) -> Result<Vec<Medium>, ControllerError> {
        let documents = ports.reads.read_typed_documents_in_shelf_dir(ReadTypedDocuments { path: input.path })?;

        Ok(documents.into_iter().map(|document| document.document).collect())
    }
}
