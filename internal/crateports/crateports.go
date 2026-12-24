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
