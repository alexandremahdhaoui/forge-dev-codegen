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

use crate::controller::{ControllerError, MenuControllerImpl, MenuMethods, MenuPorts};
use crate::types::document::Document;
use crate::types::finding::Finding;
use crate::types::guest::Guest;
use crate::types::name::Name;
use crate::types::run::ReadFile;
use crate::types::severity::Severity;
use crate::types::target::Target;

const GUESTS: &str = "guests.txt";

impl MenuMethods for MenuControllerImpl {
    fn is_copy(&self, _: &MenuPorts, input: Document) -> Result<bool, ControllerError> {
        Ok(input.path.ends_with(".copy"))
    }

    fn warn_in_copy(
        &self,
        _: &MenuPorts,
        input: Document,
    ) -> Result<Vec<Finding>, ControllerError> {
        Ok(vec![Finding {
            path: input.path,
            line: 1,
            column: 1,
            end_column: 1,
            rule: "copy".to_string(),
            message: "this file is a copy, change menu.yaml".to_string(),
            severity: Severity::Warning,
        }])
    }

    fn source_of_copy(&self, _: &MenuPorts, input: Document) -> Result<Target, ControllerError> {
        Ok(Target {
            path: input.path.trim_end_matches(".copy").to_string(),
            line: 1,
            column: 1,
            end_column: 1,
        })
    }

    fn check_prices(
        &self,
        _: &MenuPorts,
        input: Document,
    ) -> Result<Vec<Finding>, ControllerError> {
        let prices = [
            ("caviar", Severity::Error, "caviar has no price"),
            ("truffle", Severity::Warning, "truffle is out of season"),
            (
                "lobster",
                Severity::Info,
                "the price of lobster changes every day",
            ),
        ];

        Ok(prices
            .into_iter()
            .flat_map(|(dish, severity, message)| {
                places_of(dish, &input.text).map(move |place| (dish, severity, message, place))
            })
            .map(|(dish, severity, message, (line, column))| Finding {
                path: input.path.clone(),
                line,
                column,
                end_column: column + length_of(dish),
                rule: "price".to_string(),
                message: message.to_string(),
                severity,
            })
            .collect())
    }

    fn guests(&self, ports: &MenuPorts, input: Document) -> Result<Vec<Name>, ControllerError> {
        let (project, _) = input.path.rsplit_once("/weeks/").unwrap_or_default();

        Ok((1..)
            .zip(self.list_guests(ports)?)
            .map(|(line, guest)| Name {
                set: "guest".to_string(),
                end_column: 1 + length_of(&guest.name),
                name: guest.name,
                path: format!("{project}/{GUESTS}"),
                line,
                column: 1,
            })
            .collect())
    }

    fn list_guests(&self, ports: &MenuPorts) -> Result<Vec<Guest>, ControllerError> {
        let path = GUESTS.to_string();
        let file = ports.reads.read_file_in_menu_dir(ReadFile { path })?;
        let text = file.map(|file| String::from_utf8_lossy(&file.content).into_owned());

        Ok(text
            .unwrap_or_default()
            .lines()
            .map(|name| Guest {
                name: name.to_string(),
            })
            .collect())
    }
}

fn length_of(text: &str) -> i64 {
    text.chars().fold(0, |length, _| length + 1)
}

fn places_of<'a>(word: &'a str, text: &'a str) -> impl Iterator<Item = (i64, i64)> + 'a {
    (1..).zip(text.lines()).filter_map(move |(line, written)| {
        let at = written.find(word)?;

        Some((line, 1 + length_of(&written[..at])))
    })
}
