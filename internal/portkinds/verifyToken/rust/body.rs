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
use std::sync::{Mutex, MutexGuard};
use std::time::{Duration, Instant};

use jsonwebtoken::errors::ErrorKind;
use jsonwebtoken::jwk::{AlgorithmParameters, Jwk, JwkSet};
use jsonwebtoken::{decode, decode_header, Algorithm, DecodingKey, Validation};
use serde::Deserialize;

use {{ .CratePath }}port::{{ $p.Snake }}::{{ "{" }}{{ $p.Name }}, {{ $p.Error }}{{ "}" }};
use {{ .CratePath }}types::{{ $subject.Snake }}::{{ $subject.Name }};

const ISSUERS: &[&str] = &[{{ rustStrings .Spec.jwks.issuers }}];

const FETCH_TIMEOUT: Duration = Duration::from_secs(10);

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

struct CachedKey {
    jwk: Jwk,
    expires: Instant,
}

struct KeyCache {
    keys: HashMap<String, CachedKey>,
    fetch_blocked_until: Instant,
}

pub struct {{ $a.Struct }} {
    audience: String,
    url: String,
    client: reqwest::Client,
    keys: Mutex<KeyCache>,
}

impl {{ $a.Struct }} {
    pub fn new(config: {{ $a.Config }}) -> Self {
        Self {
            audience: config.audience,
            url: config.url,
            client: reqwest::Client::new(),
            keys: Mutex::new(KeyCache {
                keys: HashMap::new(),
                fetch_blocked_until: Instant::now(),
            }),
        }
    }

    fn block<T>(&self, future: impl std::future::Future<Output = T>) -> T {
        tokio::task::block_in_place(|| tokio::runtime::Handle::current().block_on(future))
    }

    fn cache(&self) -> Result<MutexGuard<'_, KeyCache>, {{ $p.Error }}> {
        self.keys.lock().map_err(|_| {{ $p.Error }}::Call {
            method: "verify".to_string(),
            source: "locking the key cache: poisoned".into(),
        })
    }

    fn window_open(&self) -> Result<bool, {{ $p.Error }}> {
        Ok(Instant::now() < self.cache()?.fetch_blocked_until)
    }

    fn cached(&self, kid: &str) -> Result<Option<Jwk>, {{ $p.Error }}> {
        let now = Instant::now();

        Ok(self
            .cache()?
            .keys
            .get(kid)
            .filter(|cached| now < cached.expires)
            .map(|cached| cached.jwk.clone()))
    }

    fn fetched(&self, kid: &str) -> Result<Option<Jwk>, {{ $p.Error }}> {
        let fetch = self.block(self.fetch());
        if fetch.is_err() {
            self.cache()?.fetch_blocked_until = Instant::now() + Duration::from_secs(LEEWAY_SECONDS);
        }
        let (set, max_age) = fetch?;
        let expires = Instant::now() + max_age;

        let keys: HashMap<String, CachedKey> = set
            .keys
            .into_iter()
            .filter_map(|jwk| Some((jwk.common.key_id.clone()?, CachedKey { jwk, expires })))
            .collect();

        let found = keys.get(kid).map(|cached| cached.jwk.clone());
        *self.cache()? = KeyCache {
            keys,
            fetch_blocked_until: expires,
        };

        Ok(found)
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

        let max_age = max_age(response.headers());
        let set = response.json::<JwkSet>().await.map_err(call)?;

        Ok((set, max_age))
    }

    fn untrusted(&self, kid: &str) -> Result<{{ $p.Error }}, {{ $p.Error }}> {
        if self.cache()?.keys.contains_key(kid) {
            return Ok(refused(format!("the key id {kid:?} names no key the verifier trusts now")));
        }

        Ok(refused(format!("no published key carries the key id {kid:?}")))
    }

    fn key(&self, kid: &str) -> Result<(DecodingKey, Algorithm), {{ $p.Error }}> {
        let found = match self.cached(kid)? {
            Some(jwk) => Some(jwk),
            None if self.window_open()? => None,
            None => self.fetched(kid)?,
        };

        let Some(jwk) = found else {
            return Err(self.untrusted(kid)?);
        };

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
