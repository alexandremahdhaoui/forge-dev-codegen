{{ .Header }}

use std::fmt::Display;

#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("{action}")]
pub struct Cause {
    action: String,
    #[source]
    source: Option<Box<Cause>>,
}

impl Cause {
    pub fn new(action: impl Into<String>) -> Self {
        Self {
            action: action.into(),
            source: None,
        }
    }

    pub fn of(action: impl Into<String>, error: impl Display) -> Self {
        Self::new(error.to_string()).during(action)
    }

    pub fn during(self, action: impl Into<String>) -> Self {
        Self {
            action: action.into(),
            source: Some(Box::new(self)),
        }
    }

    pub fn chain(&self) -> String {
        match &self.source {
            Some(source) => format!("{}: {}", self.action, source.chain()),
            None => self.action.clone(),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("calling {function}")]
pub struct ReadError {
    pub function: String,
    #[source]
    pub source: Cause,
}
