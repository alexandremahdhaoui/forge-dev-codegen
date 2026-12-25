// Copyright 2024 Alexandre Mahdhaoui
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

package hexrust

import "text/template"

var storeTemplates = template.Must(template.New("stores").Parse(`
{{- define "hiding_debug" }}
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("{{ .Name }}")
{{- range .Fields }}
            .field("{{ .Ident }}", {{ if .Secret }}&format_args!("hidden"){{ else }}&self.{{ .Ident }}{{ end }})
{{- end }}
            .finish()
    }
{{- end -}}

{{- define "digests" -}}
fn digest_of(secret: &str) -> String {
    let hex: String = aws_lc_rs::digest::digest(&aws_lc_rs::digest::SHA256, secret.as_bytes())
        .as_ref()
        .iter()
        .map(|byte| format!("{byte:02x}"))
        .collect();

    format!("sha256:{hex}")
}

fn digested(v: &{{ .Held }}) -> {{ .Held }} {
    {{ .Held }} {
{{- range .Fields }}{{ if .Secret }}
        {{ .Ident }}: digest_of(&v.{{ .Ident }}),
{{- end }}{{ end }}
        ..v.clone()
    }
}

fn rejoined(v: {{ .Row }}, held: {{ .Held }}) -> {{ .Held }} {
    {{ .Held }} {
{{- range .Fields }}
        {{ .Ident }}: {{ if .Secret }}held{{ else }}v{{ end }}.{{ .Ident }},
{{- end }}
    }
}
{{- end -}}

{{- define "as_row" }}{{ if .HasSecret }}.map({{ .Row }}::from){{ end }}{{ end -}}

{{- define "row_types" }}{{ if .HasSecret }}{{ "{" }}{{ .Held }}, {{ .Row }}{{ "}" }}{{ else }}{{ .Held }}{{ end }}{{ end -}}

{{- define "publish_or_answer" }}
{{- if .Publishes }}
        self.{{ .Publishes.PortSnake }}
            .publish(
                &v.{{ .Publishes.KeyIdent }},
                {{ .Publishes.Name }} {
{{- range .Publishes.Assigns }}
                    {{ . }}
{{- end }}
                },
            )
            .map_err(|source| {{ .Port }}Error::Put {
                id,
                source: Box::new(source),
            })?;
{{- end }}
        Ok(())
{{- end -}}

{{- define "update" }}

    fn update(&self, v: {{ .Row }}) -> Result<(), {{ .Port }}Error> {
        let id = v.{{ .KeyIdent }}.clone();
        self.update_row(&v).map_err(|source| {
            source.into_port_error(|source| {{ .Port }}Error::Put {
                id: id.clone(),
                source,
            })
        })?;
{{- template "publish_or_answer" . }}
    }
{{- end -}}

{{- define "present" }}
fn present<'de, D, T>(deserializer: D) -> Result<Option<T>, D::Error>
where
    D: serde::Deserializer<'de>,
    T: serde::Deserialize<'de>,
{
    T::deserialize(deserializer).map(Some)
}
{{- end -}}

{{- define "port" -}}
{{ .Header }}

use crate::types::{{ .Store.HeldSnake }}::{{ template "row_types" .Store }};

#[derive(Debug, thiserror::Error)]
pub enum {{ .Store.Port }}Error {
    #[error("putting {{ .Store.Snake }} {id:?}")]
    Put {
        id: String,
        #[source]
        source: Box<dyn std::error::Error + Send + Sync>,
    },
    #[error("getting {{ .Store.Snake }} {id:?}")]
    Get {
        id: String,
        #[source]
        source: Box<dyn std::error::Error + Send + Sync>,
    },
    #[error("deleting {{ .Store.Snake }} {id:?}")]
    Delete {
        id: String,
        #[source]
        source: Box<dyn std::error::Error + Send + Sync>,
    },
    #[error("looking {{ .Store.Snake }} up by {by} {value:?}")]
    Lookup {
        by: String,
        value: String,
        #[source]
        source: Box<dyn std::error::Error + Send + Sync>,
    },
    #[error("the {{ .Store.Snake }} store holds no row under {{ .Store.Key }} {key:?}")]
    Missing { key: String },
{{- if .Store.HasOneLookup }}
    #[error("the {{ .Store.Snake }} store already holds {values:?} for the lookup by {lookup}, and that lookup answers one")]
    Duplicate { lookup: String, values: String },
{{- end }}
{{- if .Store.HasPageAll }}
    #[error("paging every {{ .Store.Snake }}")]
    PageAll {
        #[source]
        source: Box<dyn std::error::Error + Send + Sync>,
    },
{{- end }}
}

impl {{ .Store.Port }}Error {
    pub fn subject(&self) -> String {
        match self {
            Self::Put { id, .. } | Self::Get { id, .. } | Self::Delete { id, .. } => id.clone(),
            Self::Lookup { value, .. } => value.clone(),
            Self::Missing { key } => key.clone(),
{{- if .Store.HasOneLookup }}
            Self::Duplicate { values, .. } => values.clone(),
{{- end }}
{{- if .Store.HasPageAll }}
            Self::PageAll { .. } => "{{ .Store.Snake }}".to_string(),
{{- end }}
        }
    }
}

{{ if .Store.Lookups }}#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum {{ .Store.Name }}Column {
{{- range .Store.Columns }}
    {{ .Variant }},
{{- end }}
}

impl {{ .Store.Name }}Column {
    pub fn property(&self) -> &'static str {
        match *self {
{{- range .Store.Columns }}
            Self::{{ .Variant }} => "{{ .Property }}",
{{- end }}
        }
    }
}
{{ end }}
{{ if .Store.Cursor }}#[derive(Debug, Clone, PartialEq, Eq)]
pub struct {{ .Store.Cursor }} {
    pub order: String,
    pub key: String,
}

impl From<&{{ .Store.Row }}> for {{ .Store.Cursor }} {
    fn from(row: &{{ .Store.Row }}) -> Self {
        Self {
            order: row.{{ .Store.OrderIdent }}.clone(),
            key: row.{{ .Store.KeyIdent }}.clone(),
        }
    }
}

{{ end }}#[cfg_attr(test, mockall::automock)]
pub trait {{ .Store.Port }}: Send + Sync {
    fn put(&self, v: {{ .Store.Held }}) -> Result<(), {{ .Store.Port }}Error>;
{{- if .Store.HasSecret }}
    fn update(&self, v: {{ .Store.Row }}) -> Result<(), {{ .Store.Port }}Error>;
{{- end }}
    fn get(&self, {{ .Store.KeyIdent }}: &str) -> Result<Option<{{ .Store.Row }}>, {{ .Store.Port }}Error>;
    fn delete(&self, {{ .Store.KeyIdent }}: &str) -> Result<(), {{ .Store.Port }}Error>;
{{- range .Store.Lookups }}
{{- if .Page }}
    fn {{ .Method }}(&self, {{ if .Args }}{{ .Args }}, {{ end }}after: {{ $.Store.PageAfter }}, limit: Option<i64>) -> Result<Vec<{{ $.Store.Row }}>, {{ $.Store.Port }}Error>;
{{- else }}
    fn {{ .Method }}(&self, {{ .Args }}) -> Result<Option<{{ $.Store.Row }}>, {{ $.Store.Port }}Error>;
{{- end }}
{{- end }}
}
{{ end -}}

{{- define "subscribe_port" -}}
{{ .Header }}

use crate::types::{{ .Event.Snake }}::{{ .Event.Name }};

#[derive(Debug, thiserror::Error)]
pub enum {{ .Event.Port }}Error {
    #[error("subscribing to {{ .Event.Snake }} events for {key:?}")]
    Subscribe {
        key: String,
        #[source]
        source: Box<dyn std::error::Error + Send + Sync>,
    },
    #[error("publishing a {{ .Event.Snake }} event for {key:?}")]
    Publish {
        key: String,
        #[source]
        source: Box<dyn std::error::Error + Send + Sync>,
    },
}

impl {{ .Event.Port }}Error {
    pub fn subject(&self) -> String {
        match self {
            Self::Subscribe { key, .. } | Self::Publish { key, .. } => key.clone(),
        }
    }
}

#[cfg_attr(test, mockall::automock)]
pub trait {{ .Event.Port }}: Send + Sync {
    fn subscribe(&self, key: &str) -> Result<std::sync::mpsc::Receiver<{{ .Event.Name }}>, {{ .Event.Port }}Error>;
    fn publish(&self, key: &str, event: {{ .Event.Name }}) -> Result<(), {{ .Event.Port }}Error>;
}
{{ end -}}

{{- define "sqlite_stamp" }}
{{- if .Stamped }}
        if !holds_the_utc_millisecond_form(&v.{{ .OrderIdent }}) {
            return Err({{ .Name }}SqliteError::Stamp {
                value: v.{{ .OrderIdent }}.clone(),
            });
        }
{{ end }}
{{- end -}}

{{- define "sqlite_body" }}
        let after = serde_json::to_string(v).map_err(|source| {{ .Name }}SqliteError::Json {
            id: id.clone(),
            source,
        })?;
{{- end -}}

{{- define "sqlite" -}}
{{ .Header }}
{{ $s := .Store }}
use std::sync::Mutex;
{{- if $s.Publishes }}
use std::sync::Arc;
{{- end }}

use rusqlite::OptionalExtension;

use crate::port::{{ $s.PortSnake }}::{{ "{" }}{{ $s.Port }}, {{ $s.Port }}Error{{ if $s.Lookups }}, {{ $s.Name }}Column{{ end }}{{ if $s.Cursor }}, {{ $s.Cursor }}{{ end }}{{ "}" }};
use crate::types::{{ $s.HeldSnake }}::{{ template "row_types" $s }};
{{- if $s.Publishes }}
use crate::port::{{ $s.Publishes.PortSnake }}::{{ $s.Publishes.Port }};
{{- if ne $s.Publishes.Name $s.Held }}
use crate::types::{{ $s.Publishes.Snake }}::{{ $s.Publishes.Name }};
{{- end }}
{{- end }}

const SCHEMA: &str = r#"{{ $s.Schema }}"#;

pub struct {{ $s.ConfigStruct }} {
    pub path: String,
}

#[derive(Debug, thiserror::Error)]
pub enum {{ $s.Name }}SqliteError {
    #[error("opening sqlite {path:?}")]
    Open {
        path: String,
        #[source]
        source: rusqlite::Error,
    },
    #[error("keeping the sqlite file {path:?} private to its owner")]
    Mode {
        path: String,
        #[source]
        source: std::io::Error,
    },
    #[error("{{ $s.SchemaError }}")]
    Schema {
        path: String,
        #[source]
        source: rusqlite::Error,
    },
    #[error("locking the sqlite connection: poisoned")]
    Poisoned,
    #[error("running sql for {{ $s.Snake }} {id:?}")]
    Sql {
        id: String,
        #[source]
        source: rusqlite::Error,
    },
    #[error("encoding {{ $s.Snake }} {id:?}")]
    Json {
        id: String,
        #[source]
        source: serde_json::Error,
    },
    #[error("the {{ $s.Snake }} sqlite store holds no row under {{ $s.Key }} {key:?}")]
    Missing { key: String },
{{- if $s.HasOneLookup }}
    #[error("the {{ $s.Snake }} sqlite store already holds {values:?} for the lookup by {lookup}, and that lookup answers one")]
    Duplicate { lookup: String, values: String },
{{- end }}
{{- if $s.Stamped }}
    #[error("the {{ $s.Snake }} sqlite store refuses {{ $s.Order }} {value:?}, {{ template "stamp_rule" }}")]
    Stamp { value: String },
{{- end }}
}

impl {{ $s.Name }}SqliteError {
    fn into_port_error(self, wrap: impl FnOnce(Box<dyn std::error::Error + Send + Sync>) -> {{ $s.Port }}Error) -> {{ $s.Port }}Error {
        match self {
            Self::Missing { key } => {{ $s.Port }}Error::Missing { key },
{{- if $s.HasOneLookup }}
            Self::Duplicate { lookup, values } => {{ $s.Port }}Error::Duplicate { lookup, values },
{{- end }}
            other => wrap(Box::new(other)),
        }
    }
}
{{- if $s.HasOneLookup }}

fn duplicate_of({{ if $s.ShowsRow }}v: &{{ $s.Held }}, {{ end }}source: &rusqlite::Error) -> Option<{{ $s.Name }}SqliteError> {
    let rusqlite::Error::SqliteFailure(failure, Some(message)) = source else {
        return None;
    };

    if failure.code != rusqlite::ErrorCode::ConstraintViolation {
        return None;
    }
{{- range $s.Lookups }}
{{- if not .Page }}

    if message == "UNIQUE constraint failed: index '{{ .Index }}'" {
        return Some({{ $s.Name }}SqliteError::Duplicate {
            lookup: "{{ .ByJoined }}".to_string(),
            values: {{ .Values }},
        });
    }
{{- end }}
{{- end }}

    None
}
{{- end }}

fn keep_private(path: &str) -> std::io::Result<()> {
    if path == ":memory:" {
        return Ok(());
    }

    if path.starts_with("file:") {
        return Err(std::io::Error::new(
            std::io::ErrorKind::InvalidInput,
            "the path is a URI, write the plain path of the file",
        ));
    }

    #[cfg(unix)]
    {
        use std::io::ErrorKind::{AlreadyExists, NotFound};
        use std::io::Read;
        use std::os::unix::fs::{OpenOptionsExt, PermissionsExt};

        const DATABASE: &[u8] = b"SQLite format 3\0";
        const PRIVATE: u32 = 0o600;

        let created = std::fs::OpenOptions::new()
            .write(true)
            .create_new(true)
            .mode(PRIVATE)
            .open(path);

        if let Err(error) = created {
            if error.kind() != AlreadyExists {
                return Err(error);
            }
        }

        for suffix in ["", "-journal", "-wal", "-shm"] {
            let place = format!("{path}{suffix}");
            let refusal = |cause: &str| {
                let message = format!("{place:?} keeps its mode, because {cause}");

                Err(std::io::Error::new(std::io::ErrorKind::InvalidInput, message))
            };

            let corrected = std::fs::metadata(&place).and_then(|held| {
                if !held.is_file() {
                    return refusal("it is no regular file");
                }

                if held.permissions().mode() & 0o777 == PRIVATE {
                    return Ok(());
                }

                if suffix.is_empty() && held.len() > 0 {
                    let mut start = Vec::new();
                    std::fs::File::open(&place)?
                        .take(DATABASE.len() as u64)
                        .read_to_end(&mut start)?;

                    if start != DATABASE {
                        return refusal("it is no SQLite database");
                    }
                }

                std::fs::set_permissions(&place, std::fs::Permissions::from_mode(PRIVATE))
            });

            match corrected {
                Err(error) if suffix.is_empty() || error.kind() != NotFound => return Err(error),
                _ => {}
            }
        }
    }

    Ok(())
}

pub struct {{ $s.Struct }} {
    connection: Mutex<rusqlite::Connection>,
{{- if $s.Publishes }}
    {{ $s.Publishes.PortSnake }}: Arc<dyn {{ $s.Publishes.Port }} + Send + Sync>,
{{- end }}
}

impl {{ $s.Struct }} {
    pub fn new(config: {{ $s.ConfigStruct }}{{ if $s.Publishes }}, {{ $s.Publishes.PortSnake }}: Arc<dyn {{ $s.Publishes.Port }} + Send + Sync>{{ end }}) -> Result<Self, {{ $s.Name }}SqliteError> {
        let path = config.path;
        keep_private(&path).map_err(|source| {{ $s.Name }}SqliteError::Mode {
            path: path.clone(),
            source,
        })?;
        let mut connection = rusqlite::Connection::open(&path).map_err(|source| {{ $s.Name }}SqliteError::Open {
            path: path.clone(),
            source,
        })?;
        connection.set_transaction_behavior(rusqlite::TransactionBehavior::Immediate);
        connection
            .execute_batch(SCHEMA)
            .map_err(|source| {{ $s.Name }}SqliteError::Schema { path, source })?;
        Ok(Self {
            connection: Mutex::new(connection),
{{- if $s.Publishes }}
            {{ $s.Publishes.PortSnake }},
{{- end }}
        })
    }

{{- if $s.Lookups }}

    fn rows_where(&self, id: &str, pairs: &[({{ $s.Name }}Column, &str)], after: {{ $s.RowsAfter }}, limit: Option<i64>) -> Result<Vec<{{ $s.Row }}>, {{ $s.Name }}SqliteError> {
        let sql = |source| {{ $s.Name }}SqliteError::Sql {
            id: id.to_string(),
            source,
        };
        let connection = self.connection.lock().map_err(|_| {{ $s.Name }}SqliteError::Poisoned)?;
        let taken = limit.unwrap_or(-1);
        let mut clauses: Vec<String> = pairs
            .iter()
            .enumerate()
            .map(|(position, (column, _))| format!("json_extract(body, '$.{}') = ?{}", column.property(), position + 1))
            .collect();
        let mut bound: Vec<&dyn rusqlite::ToSql> = pairs
            .iter()
            .map(|(_, value)| value as &dyn rusqlite::ToSql)
            .collect();
{{- if $s.HasSecret }}
        clauses.push("{{ $s.HoldsDigestsSQL }}".to_string());
{{- end }}
{{- if $s.Cursor }}

        if let Some(cursor) = after {
            clauses.push(format!("({{ $s.OrderBySQL }}) > (?{}, ?{})", bound.len() + 1, bound.len() + 2));
            bound.push(&cursor.order);
            bound.push(&cursor.key);
        }
{{- else }}

        if let Some(cursor) = &after {
            clauses.push(format!("{{ $s.KeySQL }} > ?{}", bound.len() + 1));
            bound.push(cursor);
        }
{{- end }}

        bound.push(&taken);

{{ if $s.HasSecret }}        let filter = format!(" WHERE {}", clauses.join(" AND "));
{{- else }}        let filter = if clauses.is_empty() {
            String::new()
        } else {
            format!(" WHERE {}", clauses.join(" AND "))
        };
{{- end }}
        let statement = format!(
            "SELECT body FROM {{ $s.TableSQL }}{filter} ORDER BY {{ $s.OrderBySQL }} LIMIT ?{}",
            bound.len()
        );
        let mut prepared = connection.prepare(&statement).map_err(sql)?;
        let bodies = prepared
            .query_map(&bound[..], |row| row.get::<_, String>(0))
            .map_err(sql)?
            .collect::<Result<Vec<String>, rusqlite::Error>>()
            .map_err(sql)?;

        bodies
            .iter()
            .map(|text| serde_json::from_str(text))
            .collect::<Result<Vec<{{ $s.Row }}>, serde_json::Error>>()
            .map_err(|source| {{ $s.Name }}SqliteError::Json {
                id: id.to_string(),
                source,
            })
    }
{{- end }}

{{ if $s.HasSecret }}    fn put_row(&self, v: &{{ $s.Held }}) -> Result<(), {{ $s.Name }}SqliteError> {
        self.write_row(&v.{{ $s.KeyIdent }}, |_| Ok(digested(v)))
    }

    fn update_row(&self, v: &{{ $s.Row }}) -> Result<(), {{ $s.Name }}SqliteError> {
        self.write_row(&v.{{ $s.KeyIdent }}, |before| {
            let before = before.ok_or_else(|| {{ $s.Name }}SqliteError::Missing {
                key: v.{{ $s.KeyIdent }}.clone(),
            })?;
            let held = serde_json::from_str(before).map_err(|source| {{ $s.Name }}SqliteError::Json {
                id: v.{{ $s.KeyIdent }}.clone(),
                source,
            })?;

            Ok(rejoined(v.clone(), held))
        })
    }

    fn write_row(&self, id: &str, row: impl FnOnce(Option<&str>) -> Result<{{ $s.Held }}, {{ $s.Name }}SqliteError>) -> Result<(), {{ $s.Name }}SqliteError> {
        let id = id.to_string();
{{- else }}    fn put_row(&self, v: &{{ $s.Held }}) -> Result<(), {{ $s.Name }}SqliteError> {
{{- template "sqlite_stamp" $s }}
        let id = v.{{ $s.KeyIdent }}.clone();
{{- end }}
        let sql = |source| {{ $s.Name }}SqliteError::Sql {
            id: id.clone(),
            source,
        };
{{- if not $s.HasSecret }}
{{- template "sqlite_body" $s }}
{{- end }}
        let mut connection = self.connection.lock().map_err(|_| {{ $s.Name }}SqliteError::Poisoned)?;
        let tx = connection.transaction().map_err(sql)?;
        let before: Option<String> = tx
            .query_row("SELECT body FROM {{ $s.TableSQL }} WHERE {{ $s.RowSQL }}", [&id], |row| row.get(0))
            .optional()
            .map_err(sql)?;
{{- if $s.HasSecret }}
        let v = &row(before.as_deref())?;
{{- template "sqlite_stamp" $s }}
{{- template "sqlite_body" $s }}
{{- end }}
        tx.execute(
            "INSERT INTO {{ $s.TableSQL }} ({{ $s.KeySQL }}, body) VALUES (?1, ?2) ON CONFLICT({{ $s.KeySQL }}) DO UPDATE SET body = excluded.body",
            (&id, &after),
        )
{{- if $s.HasOneLookup }}
        .map_err(|source| duplicate_of({{ if $s.ShowsRow }}v, {{ end }}&source).unwrap_or_else(|| sql(source)))?;
{{- else }}
        .map_err(sql)?;
{{- end }}
        tx.execute(
            "INSERT INTO audit (at, table_name, key, op, before, after) VALUES (datetime('now'), '{{ $s.Snake }}', ?1, 'put', ?2, ?3)",
            (&id, &before, &after),
        )
        .map_err(sql)?;
        tx.commit().map_err(sql)?;
        Ok(())
    }

    fn delete_row(&self, id: &str) -> Result<(), {{ $s.Name }}SqliteError> {
        let sql = |source| {{ $s.Name }}SqliteError::Sql {
            id: id.to_string(),
            source,
        };
        let mut connection = self.connection.lock().map_err(|_| {{ $s.Name }}SqliteError::Poisoned)?;
        let tx = connection.transaction().map_err(sql)?;
        let before: Option<String> = tx
            .query_row("SELECT body FROM {{ $s.TableSQL }} WHERE {{ $s.RowSQL }}", [id], |row| row.get(0))
            .optional()
            .map_err(sql)?;
        let Some(before) = before else {
            return Err({{ $s.Name }}SqliteError::Missing { key: id.to_string() });
        };
        tx.execute("DELETE FROM {{ $s.TableSQL }} WHERE {{ $s.KeySQL }} = ?1", [id])
            .map_err(sql)?;
        tx.execute(
            "INSERT INTO audit (at, table_name, key, op, before, after) VALUES (datetime('now'), '{{ $s.Snake }}', ?1, 'delete', ?2, NULL)",
            (id, &before),
        )
        .map_err(sql)?;
        tx.commit().map_err(sql)?;
        Ok(())
    }

{{- if $s.HasOneLookup }}

    fn one_where(&self, id: &str, pairs: &[({{ $s.Name }}Column, &str)]) -> Result<Option<{{ $s.Row }}>, {{ $s.Name }}SqliteError> {
        Ok(self.rows_where(id, pairs, None, Some(1))?.into_iter().next())
    }
{{- end }}

    fn get_row(&self, id: &str) -> Result<Option<{{ $s.Row }}>, {{ $s.Name }}SqliteError> {
        let connection = self.connection.lock().map_err(|_| {{ $s.Name }}SqliteError::Poisoned)?;
        let body: Option<String> = connection
            .query_row("SELECT body FROM {{ $s.TableSQL }} WHERE {{ $s.RowSQL }}", [id], |row| row.get(0))
            .optional()
            .map_err(|source| {{ $s.Name }}SqliteError::Sql {
                id: id.to_string(),
                source,
            })?;
        body.map(|text| serde_json::from_str(&text))
            .transpose()
            .map_err(|source| {{ $s.Name }}SqliteError::Json {
                id: id.to_string(),
                source,
            })
    }
}

impl {{ $s.Port }} for {{ $s.Struct }} {
    fn put(&self, v: {{ $s.Held }}) -> Result<(), {{ $s.Port }}Error> {
        let id = v.{{ $s.KeyIdent }}.clone();
        self.put_row(&v).map_err(|source| {
            source.into_port_error(|source| {{ $s.Port }}Error::Put {
                id: id.clone(),
                source,
            })
        })?;
{{- template "publish_or_answer" $s }}
    }
{{- if $s.HasSecret }}{{ template "update" $s }}{{ end }}

    fn get(&self, {{ $s.KeyIdent }}: &str) -> Result<Option<{{ $s.Row }}>, {{ $s.Port }}Error> {
        self.get_row({{ $s.KeyIdent }}).map_err(|source| {{ $s.Port }}Error::Get {
            id: {{ $s.KeyIdent }}.to_string(),
            source: Box::new(source),
        })
    }

    fn delete(&self, {{ $s.KeyIdent }}: &str) -> Result<(), {{ $s.Port }}Error> {
        self.delete_row({{ $s.KeyIdent }}).map_err(|source| {
            source.into_port_error(|source| {{ $s.Port }}Error::Delete {
                id: {{ $s.KeyIdent }}.to_string(),
                source,
            })
        })
    }
{{- range $s.Lookups }}
{{- if .Page }}

    fn {{ .Method }}(&self, {{ if .Args }}{{ .Args }}, {{ end }}after: {{ $s.PageAfter }}, limit: Option<i64>) -> Result<Vec<{{ $s.Row }}>, {{ $s.Port }}Error> {
        self.rows_where({{ .ReadID }}, {{ .Pairs }}, {{ $s.PassAfter }}, limit)
{{- if .All }}
            .map_err(|source| {{ $s.Port }}Error::PageAll {
                source: Box::new(source),
            })
{{- else }}
            .map_err(|source| {{ $s.Port }}Error::Lookup {
                by: "{{ .ByJoined }}".to_string(),
                value: {{ .ValueExpr }},
                source: Box::new(source),
            })
{{- end }}
    }
{{- else }}

    fn {{ .Method }}(&self, {{ .Args }}) -> Result<Option<{{ $s.Row }}>, {{ $s.Port }}Error> {
        self.one_where({{ .ReadID }}, {{ .Pairs }})
            .map_err(|source| {{ $s.Port }}Error::Lookup {
                by: "{{ .ByJoined }}".to_string(),
                value: {{ .ValueExpr }},
                source: Box::new(source),
            })
    }
{{- end }}
{{- end }}
}
{{ if $s.Stamped }}
{{ template "stamp_check" }}
{{ end }}{{ if $s.HasSecret }}
{{ template "digests" $s }}
{{ end }}{{ end -}}

{{- define "memory_store" -}}
{{ .Header }}
{{ $s := .Store }}
use std::collections::BTreeMap;
use std::sync::{Mutex, MutexGuard};
{{- if $s.Publishes }}
use std::sync::Arc;
{{- end }}

use crate::port::{{ $s.PortSnake }}::{{ "{" }}{{ $s.Port }}, {{ $s.Port }}Error{{ if $s.Lookups }}, {{ $s.Name }}Column{{ end }}{{ if $s.Cursor }}, {{ $s.Cursor }}{{ end }}{{ "}" }};
use crate::types::{{ $s.HeldSnake }}::{{ template "row_types" $s }};
{{- if $s.Publishes }}
use crate::port::{{ $s.Publishes.PortSnake }}::{{ $s.Publishes.Port }};
{{- if ne $s.Publishes.Name $s.Held }}
use crate::types::{{ $s.Publishes.Snake }}::{{ $s.Publishes.Name }};
{{- end }}
{{- end }}

pub struct {{ $s.MemoryConfigStruct }} {
    pub capacity: i64,
}

#[derive(Debug, thiserror::Error)]
pub enum {{ $s.Name }}MemoryError {
    #[error("sizing the {{ $s.Snake }} memory store: capacity {capacity} is below 1")]
    CapacityBelowOne { capacity: i64 },
    #[error("locking the {{ $s.Snake }} memory store: poisoned")]
    Poisoned,
    #[error("the {{ $s.Snake }} memory store holds its capacity of {capacity} rows and {{ $s.Key }} {key:?} is a new one")]
    Full { capacity: usize, key: String },
    #[error("the {{ $s.Snake }} memory store holds no row under {{ $s.Key }} {key:?}")]
    Missing { key: String },
{{- if $s.HasOneLookup }}
    #[error("the {{ $s.Snake }} memory store already holds {values:?} for the lookup by {lookup}, under {{ $s.Key }} {held:?}, and that lookup answers one")]
    Duplicate {
        lookup: String,
        values: String,
        held: String,
    },
{{- end }}
{{- if $s.Stamped }}
    #[error("the {{ $s.Snake }} memory store refuses {{ $s.Order }} {value:?}, {{ template "stamp_rule" }}")]
    Stamp { value: String },
{{- end }}
}

impl {{ $s.Name }}MemoryError {
    fn into_port_error(self, wrap: impl FnOnce(Box<dyn std::error::Error + Send + Sync>) -> {{ $s.Port }}Error) -> {{ $s.Port }}Error {
        match self {
            Self::Missing { key } => {{ $s.Port }}Error::Missing { key },
{{- if $s.HasOneLookup }}
            Self::Duplicate { lookup, values, .. } => {{ $s.Port }}Error::Duplicate { lookup, values },
{{- end }}
            other => wrap(Box::new(other)),
        }
    }
}

type Rows = BTreeMap<String, {{ $s.Held }}>;

pub struct {{ $s.MemoryStruct }} {
    capacity: usize,
    rows: Mutex<Rows>,
{{- if $s.Publishes }}
    {{ $s.Publishes.PortSnake }}: Arc<dyn {{ $s.Publishes.Port }} + Send + Sync>,
{{- end }}
}

impl {{ $s.MemoryStruct }} {
    pub fn new(config: {{ $s.MemoryConfigStruct }}{{ if $s.Publishes }}, {{ $s.Publishes.PortSnake }}: Arc<dyn {{ $s.Publishes.Port }} + Send + Sync>{{ end }}) -> Result<Self, {{ $s.Name }}MemoryError> {
        let capacity = usize::try_from(config.capacity)
            .ok()
            .filter(|capacity| *capacity >= 1)
            .ok_or({{ $s.Name }}MemoryError::CapacityBelowOne {
                capacity: config.capacity,
            })?;

        Ok(Self {
            capacity,
            rows: Mutex::new(BTreeMap::new()),
{{- if $s.Publishes }}
            {{ $s.Publishes.PortSnake }},
{{- end }}
        })
    }

    fn rows(&self) -> Result<MutexGuard<'_, Rows>, {{ $s.Name }}MemoryError> {
        self.rows.lock().map_err(|_| {{ $s.Name }}MemoryError::Poisoned)
    }

{{ if $s.HasSecret }}    fn put_row(&self, v: &{{ $s.Held }}) -> Result<(), {{ $s.Name }}MemoryError> {
        let mut rows = self.rows()?;

        self.write_row(&mut rows, &digested(v))
    }

    fn update_row(&self, v: &{{ $s.Row }}) -> Result<(), {{ $s.Name }}MemoryError> {
        let mut rows = self.rows()?;
        let held = rows.get(&v.{{ $s.KeyIdent }}).cloned().ok_or_else(|| {{ $s.Name }}MemoryError::Missing {
            key: v.{{ $s.KeyIdent }}.clone(),
        })?;

        self.write_row(&mut rows, &rejoined(v.clone(), held))
    }

    fn write_row(&self, rows: &mut Rows, v: &{{ $s.Held }}) -> Result<(), {{ $s.Name }}MemoryError> {
{{- else }}    fn put_row(&self, v: &{{ $s.Held }}) -> Result<(), {{ $s.Name }}MemoryError> {
{{- end }}
{{- if $s.Stamped }}
        if !holds_the_utc_millisecond_form(&v.{{ $s.OrderIdent }}) {
            return Err({{ $s.Name }}MemoryError::Stamp {
                value: v.{{ $s.OrderIdent }}.clone(),
            });
        }
{{ end }}
{{ if not $s.HasSecret }}        let mut rows = self.rows()?;
{{ end }}        let key = v.{{ $s.KeyIdent }}.clone();

        if rows.len() >= self.capacity && !rows.contains_key(&key) {
            return Err({{ $s.Name }}MemoryError::Full {
                capacity: self.capacity,
                key,
            });
        }
{{- if $s.HasOneLookup }}

        for (held, row) in rows.iter() {
            if held == &key {
                continue;
            }
{{- range $s.Lookups }}
{{- if not .Page }}

            if {{ .MemoryMatch }} {
                return Err({{ $s.Name }}MemoryError::Duplicate {
                    lookup: "{{ .ByJoined }}".to_string(),
                    values: {{ .Values }},
                    held: held.clone(),
                });
            }
{{- end }}
{{- end }}
        }
{{- end }}

        rows.insert(key, v.clone());

        Ok(())
    }

{{- if $s.Lookups }}

    fn rows_where(&self, pairs: &[({{ $s.Name }}Column, &str)], after: {{ $s.RowsAfter }}, limit: Option<i64>) -> Result<Vec<{{ $s.Row }}>, {{ $s.Name }}MemoryError> {
        let rows = self.rows()?;
        let taken = usize::try_from(limit.unwrap_or(-1)).unwrap_or(usize::MAX);
{{- if $s.Cursor }}
        let mut matching: Vec<&{{ $s.Held }}> = rows
            .values()
            .filter(|row| {
                pairs
                    .iter()
                    .all(|(column, value)| field_of(row, *column) == *value)
            })
            .collect();

        matching.sort_by(|left, right| {
            left.{{ $s.OrderIdent }}
                .cmp(&right.{{ $s.OrderIdent }})
                .then_with(|| left.{{ $s.KeyIdent }}.cmp(&right.{{ $s.KeyIdent }}))
        });

        Ok(matching
            .into_iter()
            .filter(|row| {
                after.is_none_or(|cursor| {
                    (row.{{ $s.OrderIdent }}.as_str(), row.{{ $s.KeyIdent }}.as_str()) > (cursor.order.as_str(), cursor.key.as_str())
                })
            })
            .take(taken)
            .cloned(){{ template "as_row" $s }}
            .collect())
{{- else }}

        Ok(rows
            .iter()
            .filter(|(key, _)| after.is_none_or(|cursor| key.as_str() > cursor))
            .map(|(_, row)| row)
            .filter(|row| {
                pairs
                    .iter()
                    .all(|(column, value)| field_of(row, *column) == *value)
            })
            .take(taken)
            .cloned(){{ template "as_row" $s }}
            .collect())
{{- end }}
    }
{{- end }}
}
{{ if $s.Lookups }}
fn field_of(row: &{{ $s.Held }}, column: {{ $s.Name }}Column) -> String {
    match (column, row) {
{{- range $s.Columns }}
        ({{ $s.Name }}Column::{{ .Variant }}, row) => row.{{ .Ident }}.clone(),
{{- end }}
    }
}
{{ end }}

impl {{ $s.Port }} for {{ $s.MemoryStruct }} {
    fn put(&self, v: {{ $s.Held }}) -> Result<(), {{ $s.Port }}Error> {
        let id = v.{{ $s.KeyIdent }}.clone();
        self.put_row(&v).map_err(|source| {
            source.into_port_error(|source| {{ $s.Port }}Error::Put {
                id: id.clone(),
                source,
            })
        })?;
{{- template "publish_or_answer" $s }}
    }
{{- if $s.HasSecret }}{{ template "update" $s }}{{ end }}

    fn get(&self, {{ $s.KeyIdent }}: &str) -> Result<Option<{{ $s.Row }}>, {{ $s.Port }}Error> {
        let rows = self.rows().map_err(|source| {{ $s.Port }}Error::Get {
            id: {{ $s.KeyIdent }}.to_string(),
            source: Box::new(source),
        })?;

        Ok(rows.get({{ $s.KeyIdent }}).cloned(){{ template "as_row" $s }})
    }

    fn delete(&self, {{ $s.KeyIdent }}: &str) -> Result<(), {{ $s.Port }}Error> {
        let refuse = |source: {{ $s.Name }}MemoryError| {
            source.into_port_error(|source| {{ $s.Port }}Error::Delete {
                id: {{ $s.KeyIdent }}.to_string(),
                source,
            })
        };
        let mut rows = self.rows().map_err(refuse)?;

        rows.remove({{ $s.KeyIdent }})
            .map(|_| ())
            .ok_or_else(|| refuse({{ $s.Name }}MemoryError::Missing {
                key: {{ $s.KeyIdent }}.to_string(),
            }))
    }
{{- range $s.Lookups }}
{{- if .Page }}

    fn {{ .Method }}(&self, {{ if .Args }}{{ .Args }}, {{ end }}after: {{ $s.PageAfter }}, limit: Option<i64>) -> Result<Vec<{{ $s.Row }}>, {{ $s.Port }}Error> {
        self.rows_where({{ .Pairs }}, {{ $s.PassAfter }}, limit)
{{- if .All }}
            .map_err(|source| {{ $s.Port }}Error::PageAll {
                source: Box::new(source),
            })
{{- else }}
            .map_err(|source| {{ $s.Port }}Error::Lookup {
                by: "{{ .ByJoined }}".to_string(),
                value: {{ .ValueExpr }},
                source: Box::new(source),
            })
{{- end }}
    }
{{- else }}

    fn {{ .Method }}(&self, {{ .Args }}) -> Result<Option<{{ $s.Row }}>, {{ $s.Port }}Error> {
        self.rows_where({{ .Pairs }}, None, Some(1))
            .map(|found| found.into_iter().next())
            .map_err(|source| {{ $s.Port }}Error::Lookup {
                by: "{{ .ByJoined }}".to_string(),
                value: {{ .ValueExpr }},
                source: Box::new(source),
            })
    }
{{- end }}
{{- end }}
}
{{ if $s.Stamped }}
{{ template "stamp_check" }}
{{ end }}{{ if $s.HasSecret }}
{{ template "digests" $s }}
{{ end }}{{ end -}}

{{- define "stamp_rule" -}}
a date-time order value is written in the UTC millisecond form YYYY-MM-DDTHH:MM:SS.mmmZ
{{- end -}}

{{- define "stamp_check" -}}
fn holds_the_utc_millisecond_form(value: &str) -> bool {
    value.len() == 24
        && value.bytes().enumerate().all(|(position, byte)| match position {
            4 | 7 => byte == b'-',
            10 => byte == b'T',
            13 | 16 => byte == b':',
            19 => byte == b'.',
            23 => byte == b'Z',
            _ => byte.is_ascii_digit(),
        })
}
{{- end -}}

{{- define "memory_feed" -}}
{{ .Header }}
{{ $e := .Event }}
use std::collections::HashMap;
use std::sync::mpsc::{channel, Receiver, Sender};
use std::sync::{Mutex, MutexGuard};

use crate::port::{{ $e.PortSnake }}::{{ "{" }}{{ $e.Port }}, {{ $e.Port }}Error{{ "}" }};
use crate::types::{{ $e.Snake }}::{{ $e.Name }};

#[derive(Default)]
pub struct {{ $e.MemoryConfigStruct }} {}

#[derive(Debug, thiserror::Error)]
pub enum {{ $e.Name }}MemoryError {
    #[error("locking the {{ $e.Snake }} memory feed: poisoned")]
    Poisoned,
    #[error("opening the {{ $e.Snake }} memory feed: the key is empty")]
    EmptyKey,
}

type Listeners = HashMap<String, Vec<Sender<{{ $e.Name }}>>>;

pub struct {{ $e.MemoryStruct }} {
    listeners: Mutex<Listeners>,
}

impl {{ $e.MemoryStruct }} {
    pub fn new(config: {{ $e.MemoryConfigStruct }}) -> Self {
        let {{ $e.MemoryConfigStruct }} {} = config;

        Self {
            listeners: Mutex::new(HashMap::new()),
        }
    }

    fn listeners(&self) -> Result<MutexGuard<'_, Listeners>, {{ $e.Name }}MemoryError> {
        self.listeners
            .lock()
            .map_err(|_| {{ $e.Name }}MemoryError::Poisoned)
    }
}

impl {{ $e.Port }} for {{ $e.MemoryStruct }} {
    fn subscribe(&self, key: &str) -> Result<Receiver<{{ $e.Name }}>, {{ $e.Port }}Error> {
        let refuse = |source: {{ $e.Name }}MemoryError| {{ $e.Port }}Error::Subscribe {
            key: key.to_string(),
            source: Box::new(source),
        };

        if key.is_empty() {
            return Err(refuse({{ $e.Name }}MemoryError::EmptyKey));
        }

        let (sender, receiver) = channel();

        self.listeners()
            .map_err(refuse)?
            .entry(key.to_string())
            .or_default()
            .push(sender);

        Ok(receiver)
    }

    fn publish(&self, key: &str, event: {{ $e.Name }}) -> Result<(), {{ $e.Port }}Error> {
        let mut listeners = self
            .listeners()
            .map_err(|source| {{ $e.Port }}Error::Publish {
                key: key.to_string(),
                source: Box::new(source),
            })?;

        let Some(senders) = listeners.get_mut(key) else {
            return Ok(());
        };

        senders.retain(|sender| sender.send(event.clone()).is_ok());

        if senders.is_empty() {
            listeners.remove(key);
        }

        Ok(())
    }
}
{{ end -}}
`))
