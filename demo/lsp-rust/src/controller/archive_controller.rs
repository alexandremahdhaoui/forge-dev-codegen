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
use crate::types::menu::Menu;
use crate::types::run::ReadTypedDocuments;
use crate::types::served_dish::ServedDish;

impl ArchiveMethods for ArchiveControllerImpl {
    fn list_dishes(&self, ports: &ArchivePorts) -> Result<Vec<ServedDish>, ControllerError> {
        let menus = ports.reads.read_typed_documents_in_archive_dir(every_menu())?;

        Ok(menus
            .into_iter()
            .flat_map(|menu| {
                let path = menu.path;

                menu.document
                    .dishes
                    .into_keys()
                    .map(move |name| ServedDish {
                        menu: path.clone(),
                        name,
                    })
            })
            .collect())
    }

    fn list_menus(&self, ports: &ArchivePorts) -> Result<Vec<Menu>, ControllerError> {
        let menus = ports.reads.read_typed_documents_in_archive_dir(every_menu())?;

        Ok(menus.into_iter().map(|menu| menu.document).collect())
    }
}

fn every_menu() -> ReadTypedDocuments {
    ReadTypedDocuments { path: String::new() }
}
