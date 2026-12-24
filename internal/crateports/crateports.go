package crateports

const (
	TicketVerifierPort = "TicketVerifier"
	TokenSourcePort    = "TokenSource"
	SubjectType        = "Subject"

	TicketVerifierModule = "port::ticket_verifier"
	TokenSourceModule    = "port::token_source"
	SubjectModule        = "types::subject"

	TicketVerifierFile = "zz_generated_ticket_verifier.rs"
	TokenSourceFile    = "zz_generated_token_source.rs"
	SubjectFile        = "zz_generated_subject.rs"
)

type Port struct {
	Trait  string
	Module string
	Alias  string
	Layer  string
	File   string
	Source func(header string) string
}

func Known() []Port {
	return []Port{
		{Trait: TicketVerifierPort, Module: TicketVerifierModule, Alias: "ticket_verifier", Layer: "port", File: TicketVerifierFile},
		{Trait: TokenSourcePort, Module: TokenSourceModule, Alias: "token_source", Layer: "port", File: TokenSourceFile, Source: TokenSourceSource},
	}
}

const SecretAdapterKind = "secret"

func Lookup(trait string) (Port, bool) {
	for _, port := range Known() {
		if port.Trait == trait {
			return port, true
		}
	}

	return Port{}, false
}

func Subject() Port {
	return Port{Trait: SubjectType, Module: SubjectModule, Alias: "subject", Layer: "types", File: SubjectFile, Source: SubjectSource}
}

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
