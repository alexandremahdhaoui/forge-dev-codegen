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

package crateports

const (
	TicketVerifierPort = "TicketVerifier"
	TokenSourcePort    = "TokenSource"
	SubjectType        = "Subject"

	TicketVerifierModule = "port::ticket_verifier"
	TokenSourceModule    = "port::token_source"
	SubjectModule        = "types::subject"
)

const SecretAdapterKind = "secret"

func SubjectSource(header string) string {
	return header + `

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Subject {
    pub id: String,
}
`
}

func TokenSourceSource(header string) string {
	return header + `

#[derive(Debug, thiserror::Error)]
pub enum TokenSourceError {
    #[error("reading the current token: {reason}")]
    Unavailable { reason: String },
}

impl TokenSourceError {
    pub fn subject(&self) -> String {
        "token_source".to_string()
    }
}

#[cfg_attr(test, mockall::automock)]
pub trait TokenSource: Send + Sync {
    fn token(&self) -> Result<String, TokenSourceError>;
}
`
}
