{{- define "secret" -}}
{{ .Header }}
{{ $p := .Port }}{{ $a := .Adapter }}{{ $subject := .Spec.subject }}
use aws_lc_rs::constant_time::verify_slices_are_equal;

use {{ .CratePath }}port::{{ $p.Snake }}::{{ "{" }}{{ $p.Name }}, {{ $p.Error }}{{ "}" }};
use {{ .CratePath }}types::{{ $subject.Snake }}::{{ if $subject.NamesAUser }}{{ "{" }}IdWithoutUuid, {{ $subject.Name }}{{ "}" }}{{ else }}{{ $subject.Name }}{{ end }};

#[derive(Default)]
pub struct {{ $a.Config }} {
    pub secret: String,
{{- range $subject.Properties }}
    pub {{ .Field }}: String,
{{- end }}
}

pub struct {{ $a.Struct }} {
    secret: String,
    subject: {{ $subject.Name }},
}

impl {{ $a.Struct }} {
{{- if $subject.NamesAUser }}
    pub fn new(config: {{ $a.Config }}) -> Result<Self, IdWithoutUuid> {
        let subject = {{ $subject.Name }} { {{ $subject.Field }}: config.{{ $subject.Field }} };

        Ok(Self {
            secret: config.secret,
            subject: subject.with_a_uuid("the setting {{ camel (printf "%s_secret_%s" $p.Snake $subject.Field) }}")?,
        })
    }
{{- else }}
    pub fn new(config: {{ $a.Config }}) -> Self {
        Self {
            secret: config.secret,
            subject: {{ $subject.Name }} {
{{- range $subject.Properties }}
                {{ .Field }}: config.{{ .Field }},
{{- end }}
            },
        }
    }
{{- end }}
}

impl {{ $p.Name }} for {{ $a.Struct }} {
    fn verify(&self, offered: &str) -> Result<{{ $subject.Name }}, {{ $p.Error }}> {
        if verify_slices_are_equal(offered.as_bytes(), self.secret.as_bytes()).is_err() {
            return Err({{ $p.Error }}::Refused {
                method: "verify".to_string(),
                reason: "the offered string does not match the configured secret".to_string(),
            });
        }

        Ok(self.subject.clone())
    }
}
{{ end -}}

{{- define "jwks" -}}
{{ .Header }}
{{ $p := .Port }}{{ $a := .Adapter }}{{ $subject := .Spec.subject }}
use std::collections::HashMap;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use jsonwebtoken::errors::ErrorKind;
use jsonwebtoken::jwk::{AlgorithmParameters, Jwk, JwkSet};
use jsonwebtoken::{decode, decode_header, Algorithm, DecodingKey, Validation};
use serde::Deserialize;

use {{ .CratePath }}port::{{ $p.Snake }}::{{ "{" }}{{ $p.Name }}, {{ $p.Error }}{{ "}" }};
use {{ .CratePath }}types::{{ $subject.Snake }}::{{ $subject.Name }};

const ISSUERS: &[&str] = &[{{ rustStrings .Spec.jwks.issuers }}];

const PAUSE_BETWEEN_FETCHES: Duration = Duration::from_secs(60);

const LONGEST_MAX_AGE: Duration = Duration::from_secs(365 * 24 * 60 * 60);

const LEEWAY_SECONDS: u64 = 60;

const REQUIRED_CLAIMS: &[&str] = &["exp", "iss", "aud"];

pub struct {{ $a.Config }} {
    pub audience: String,
    pub url: String,
    pub time_limit: Duration,
}

#[derive(Deserialize)]
struct {{ $a.Struct }}Claims {
{{- range $subject.Properties }}
    #[serde(rename = "{{ .Name }}")]
    {{ .Field }}: String,
{{- end }}
    email_verified: Option<bool>,
}

struct KeyCache {
    keys: Result<HashMap<String, Jwk>, FetchError>,
    next_fetch: Instant,
}

#[derive(Clone, Debug, thiserror::Error)]
#[error("fetching the key set from the address in {setting}")]
struct FetchError {
    setting: &'static str,
    #[source]
    source: Arc<reqwest::Error>,
}

pub struct {{ $a.Struct }} {
    audience: String,
    url: String,
    time_limit: Duration,
    client: reqwest::Client,
    keys: Mutex<KeyCache>,
}

#[allow(dead_code)]
trait SystemWithoutTcpUserTimeout {
    fn tcp_user_timeout(self, time_limit: Duration) -> Self;
}

impl SystemWithoutTcpUserTimeout for reqwest::ClientBuilder {
    fn tcp_user_timeout(self, _: Duration) -> Self {
        self
    }
}

impl {{ $a.Struct }} {
    pub fn new(config: {{ $a.Config }}) -> Self {
        let client = reqwest::Client::builder().tcp_user_timeout(config.time_limit).build();

        Self {
            audience: config.audience,
            url: config.url,
            time_limit: config.time_limit,
            client: client.expect("the settings of the client are valid"),
            keys: Mutex::new(KeyCache {
                keys: Ok(HashMap::new()),
                next_fetch: Instant::now(),
            }),
        }
    }

    fn published(&self, kid: &str) -> Result<Jwk, {{ $p.Error }}> {
        let mut cache = self.keys.lock().map_err(|_| {{ $p.Error }}::Call {
            method: "verify".to_string(),
            source: "locking the key cache: poisoned".into(),
        })?;

        let keeps_the_keys = Instant::now() < cache.next_fetch;

        if !keeps_the_keys {
            let fetched = tokio::runtime::Handle::current().block_on(self.fetch());
            if fetched.as_ref().is_err_and(|cause| cause.is_timeout()) {
                eprintln!("{}", crate::types::logs::warn(format_args!("calling the login server of {{ $p.Name }}: no answer came within the timeLimit of {:?}", self.time_limit)));
            }

            let pause = fetched.as_ref().map_or(PAUSE_BETWEEN_FETCHES, |(_, lifetime)| *lifetime);

            *cache = KeyCache {
                keys: fetched.map(|(keys, _)| keys).map_err(|source| FetchError {
                    setting: "{{ camel (printf "%s_jwks_url" $p.Snake) }}",
                    source: Arc::new(source.without_url()),
                }),
                next_fetch: Instant::now() + pause,
            };
        }

        let keys = cache.keys.as_ref().map_err(|cause| {{ $p.Error }}::Unavailable {
            method: "verify".to_string(),
            reason: "the login server is not available, try again",
            source: Box::new(cause.clone()),
        })?;

        keys.get(kid).cloned().ok_or_else(|| {
            if keeps_the_keys {
                let pause = cache.next_fetch.saturating_duration_since(Instant::now()).as_secs();
                eprintln!("{}", crate::types::logs::warn(format_args!("refusing a token for {{ $p.Name }}: no published key has its key id, and the program loads the keys again in {pause}s")));
            }

            refused(format!("no published key carries the key id {kid:?}"))
        })
    }

    async fn fetch(&self) -> Result<(HashMap<String, Jwk>, Duration), reqwest::Error> {
        let response = self
            .client
            .get(&self.url)
            .timeout(self.time_limit)
            .send()
            .await?
            .error_for_status()?;

        let lifetime = max_age(response.headers()).clamp(PAUSE_BETWEEN_FETCHES, LONGEST_MAX_AGE);
        let set: JwkSet = response.json().await?;
        let keys = set
            .keys
            .into_iter()
            .filter_map(|jwk| Some((jwk.common.key_id.clone()?, jwk)))
            .collect();

        Ok((keys, lifetime))
    }

    fn key(&self, kid: &str) -> Result<(DecodingKey, Algorithm), {{ $p.Error }}> {
        let jwk = tokio::task::block_in_place(|| self.published(kid))?;

        if let AlgorithmParameters::OctetKey(_) = jwk.algorithm {
            return Err(refused(format!(
                "the key {kid:?} is symmetric and anyone can read a published key set"
            )));
        }

        let named = jwk
            .common
            .key_algorithm
            .ok_or_else(|| refused(format!("the key {kid:?} names no algorithm")))?;

        let algorithm = Algorithm::try_from(named)
            .map_err(|_| refused(format!("the key {kid:?} names the algorithm {named} that verifies no token")))?;

        let key = DecodingKey::from_jwk(&jwk)
            .map_err(|source| refused(format!("reading the key {kid:?}: {source}")))?;

        Ok((key, algorithm))
    }
}

fn max_age(headers: &reqwest::header::HeaderMap) -> Duration {
    let seconds = headers
        .get_all(reqwest::header::CACHE_CONTROL)
        .iter()
        .filter_map(|value| value.to_str().ok())
        .flat_map(|value| value.split(','))
        .find_map(|directive| directive.trim().strip_prefix("max-age=")?.parse::<u64>().ok())
        .unwrap_or(0);

    Duration::from_secs(seconds)
}

fn refused(reason: String) -> {{ $p.Error }} {
    {{ $p.Error }}::Refused {
        method: "verify".to_string(),
        reason,
    }
}

fn rejection(kind: &ErrorKind, kid: &str) -> String {
    match kind {
        ErrorKind::ExpiredSignature => "the token expired".to_string(),
        ErrorKind::InvalidAudience => "the token names another audience".to_string(),
        ErrorKind::InvalidIssuer => "the token names another issuer".to_string(),
        ErrorKind::InvalidSignature => format!("the token signature does not match the key {kid:?}"),
        ErrorKind::MissingRequiredClaim(claim) => format!("the token carries no {claim} claim"),
        ErrorKind::Json(source) => format!("reading the token claims: {source}"),
        other => format!("verifying the token against the key {kid:?}: {other:?}"),
    }
}

impl {{ $p.Name }} for {{ $a.Struct }} {
    fn verify(&self, offered: &str) -> Result<{{ $subject.Name }}, {{ $p.Error }}> {
        let header = decode_header(offered)
            .map_err(|source| refused(format!("reading the token header: {source}")))?;

        let kid = header
            .kid
            .ok_or_else(|| refused("the token header names no key id".to_string()))?;

        let (key, algorithm) = self.key(&kid)?;

        let mut validation = Validation::new(algorithm);
        validation.set_issuer(ISSUERS);
        validation.set_audience(&[&self.audience]);
        validation.set_required_spec_claims(REQUIRED_CLAIMS);
        validation.leeway = LEEWAY_SECONDS;

        let claims = decode::<{{ $a.Struct }}Claims>(offered, &key, &validation)
            .map_err(|source| refused(rejection(source.kind(), &kid)))?
            .claims;

        if claims.email_verified != Some(true) {
            return Err(refused("the token email_verified claim is not true".to_string()));
        }

        Ok({{ $subject.Name }} {
{{- range $subject.Properties }}
            {{ .Field }}: claims.{{ .Field }},
{{- end }}
        })
    }
}
{{ end -}}
