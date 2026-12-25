{{- define "secret" -}}
{{ .Header }}
{{ $p := .Port }}{{ $a := .Adapter }}{{ $subject := .Spec.subject }}
use aws_lc_rs::constant_time::verify_slices_are_equal;

use {{ .CratePath }}port::{{ $p.Snake }}::{{ "{" }}{{ $p.Name }}, {{ $p.Error }}{{ "}" }};
use {{ .CratePath }}types::{{ $subject.Snake }}::{{ $subject.Name }};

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
use std::sync::Mutex;
use std::time::{Duration, Instant};

use jsonwebtoken::errors::ErrorKind;
use jsonwebtoken::jwk::{AlgorithmParameters, Jwk, JwkSet};
use jsonwebtoken::{decode, decode_header, Algorithm, DecodingKey, Validation};
use serde::Deserialize;

use {{ .CratePath }}port::{{ $p.Snake }}::{{ "{" }}{{ $p.Name }}, {{ $p.Error }}{{ "}" }};
use {{ .CratePath }}types::{{ $subject.Snake }}::{{ $subject.Name }};

const ISSUERS: &[&str] = &[{{ rustStrings .Spec.jwks.issuers }}];

const FETCH_TIMEOUT: Duration = Duration::from_secs(10);

const PAUSE_BETWEEN_FETCHES: Duration = Duration::from_secs(60);

const LONGEST_MAX_AGE: Duration = Duration::from_secs(365 * 24 * 60 * 60);

const LEEWAY_SECONDS: u64 = 60;

const REQUIRED_CLAIMS: &[&str] = &["exp", "iss", "aud"];

pub struct {{ $a.Config }} {
    pub audience: String,
    pub url: String,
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
    keys: HashMap<String, Jwk>,
    expires: Instant,
    next_fetch: Instant,
}

pub struct {{ $a.Struct }} {
    audience: String,
    url: String,
    client: reqwest::Client,
    keys: Mutex<KeyCache>,
}

impl {{ $a.Struct }} {
    pub fn new(config: {{ $a.Config }}) -> Self {
        let now = Instant::now();

        Self {
            audience: config.audience,
            url: config.url,
            client: reqwest::Client::new(),
            keys: Mutex::new(KeyCache {
                keys: HashMap::new(),
                expires: now,
                next_fetch: now,
            }),
        }
    }

    fn published(&self, kid: &str) -> Result<Jwk, {{ $p.Error }}> {
        let mut cache = self.keys.lock().map_err(|_| {{ $p.Error }}::Call {
            method: "verify".to_string(),
            source: "locking the key cache: poisoned".into(),
        })?;

        if Instant::now() >= cache.next_fetch {
            let fetched = tokio::runtime::Handle::current().block_on(self.fetch());
            if fetched.is_err() {
                cache.next_fetch = Instant::now() + PAUSE_BETWEEN_FETCHES;
            }

            let (set, lifetime) = fetched?;
            let expires = Instant::now() + lifetime;

            *cache = KeyCache {
                keys: set
                    .keys
                    .into_iter()
                    .filter_map(|jwk| Some((jwk.common.key_id.clone()?, jwk)))
                    .collect(),
                expires,
                next_fetch: expires,
            };
        }

        let jwk = cache
            .keys
            .get(kid)
            .ok_or_else(|| refused(format!("no published key carries the key id {kid:?}")))?;

        if Instant::now() >= cache.expires {
            return Err(refused(format!("the key id {kid:?} names no key the verifier trusts now")));
        }

        Ok(jwk.clone())
    }

    async fn fetch(&self) -> Result<(JwkSet, Duration), {{ $p.Error }}> {
        let call = |source: reqwest::Error| {{ $p.Error }}::Call {
            method: "verify".to_string(),
            source: Box::new(source),
        };

        let response = self
            .client
            .get(&self.url)
            .timeout(FETCH_TIMEOUT)
            .send()
            .await
            .and_then(|response| response.error_for_status())
            .map_err(call)?;

        let lifetime = max_age(response.headers()).clamp(PAUSE_BETWEEN_FETCHES, LONGEST_MAX_AGE);
        let set = response.json::<JwkSet>().await.map_err(call)?;

        Ok((set, lifetime))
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
