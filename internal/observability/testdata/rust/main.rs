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

use std::sync::Arc;
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use sample::adapter::observability_collector::{
    ObservabilityCollector, ObservabilityCollectorConfig,
};
use sample::adapter::observability_directory::{
    ObservabilityDirectory, ObservabilityDirectoryConfig,
};
use sample::controller::{
    ObservabilityController, ObservabilityControllerImpl, ObservabilityControllerPorts,
};
use sample::port::observability::{Observability, ObservabilityError};
use sample::types::observability::{
    ActiveRequest, AttributeValue, Attributes, Call, Event, Instrument, Measurement, Message,
    OpenedTrace, Request, SessionsChanged, Span,
};

const FIRST_EVENT: &str = r#"{"time":"2025-12-25T18:00:00.123Z","object":"Stay","objectId":"a \"b\" <ü>","changedFields":["checkedOutAt","room"]}"#;
const SECOND_EVENT: &str = r#"{"time":"2025-12-25T18:00:01.000Z","object":"Guest"}"#;

fn at(milliseconds: u64) -> SystemTime {
    UNIX_EPOCH + Duration::from_millis(milliseconds)
}

fn attributes() -> Attributes {
    Attributes::from([
        ("operation", AttributeValue::Text("checkOut".to_string())),
        ("http.response.status_code", AttributeValue::Integer(200)),
        (
            "text",
            AttributeValue::Text("a \"b\"\n<ü> \u{2028}".to_string()),
        ),
    ])
}

fn duration(time: SystemTime, value: f64) -> Measurement {
    Measurement {
        time,
        name: "http.server.request.duration",
        instrument: Instrument::Histogram,
        unit: "s",
        value,
        attributes: attributes(),
    }
}

fn span(parent_span_id: Option<String>, attributes: Attributes) -> Span {
    Span {
        started_at: at(1_766_685_600_123),
        duration: Duration::from_nanos(48_000_250),
        name: "checkOut".to_string(),
        trace_id: "4bf92f3577b34da6a3ce929d0e0e4736".to_string(),
        span_id: "00f067aa0ba902b7".to_string(),
        parent_span_id,
        attributes,
    }
}

fn request(
    operation: Option<&'static str>,
    method: &str,
    route: Option<&'static str>,
    status: Option<u16>,
) -> Request {
    Request {
        started_at: at(1_766_685_600_123),
        duration: Duration::from_millis(48),
        operation,
        method: method.to_string(),
        route,
        status,
        trace_id: "4bf92f3577b34da6a3ce929d0e0e4736".to_string(),
        span_id: "00f067aa0ba902b7".to_string(),
        parent_span_id: Some("b7ad6b7169203331".to_string()),
    }
}

fn controller(port: &Arc<dyn Observability>) -> ObservabilityControllerImpl {
    ObservabilityControllerImpl::new(ObservabilityControllerPorts {
        observability: Arc::clone(port),
    })
}

fn run(case: &str, port: &Arc<dyn Observability>) -> Result<(), Box<dyn std::error::Error>> {
    match case {
        "values" => {
            port.measure(&duration(at(1_766_685_600_123), 0.048))?;
            port.measure(&Measurement {
                name: "http.server.active_requests",
                instrument: Instrument::UpDownCounter,
                unit: "{request}",
                value: -1.0,
                attributes: Attributes::new(),
                ..duration(at(0), 0.0)
            })?;
            port.trace(&span(None, attributes()))?;
            port.trace(&span(
                Some("b7ad6b7169203331".to_string()),
                Attributes::new(),
            ))?;
        }
        "days" => {
            for day in 0..20_000 {
                port.measure(&duration(at(day * 86_400_000 + day * 4_321), 1.0))?;
            }
        }
        "parallel" => std::thread::scope(|threads| {
            for _ in 0..8 {
                threads.spawn(|| {
                    for _ in 0..500 {
                        port.measure(&duration(at(0), 0.5)).unwrap();
                    }
                });
            }
        }),
        "infinite" => port.measure(&duration(at(0), f64::INFINITY))?,
        "none" => port.measure(&duration(at(0), f64::NAN))?,
        "early measurement" => {
            port.measure(&duration(UNIX_EPOCH - Duration::from_secs(1), 1.0))?;
        }
        "early span" => port.trace(&Span {
            started_at: UNIX_EPOCH - Duration::from_secs(1),
            ..span(None, Attributes::new())
        })?,
        "empty parent" => port.trace(&span(Some(String::new()), Attributes::new()))?,
        "requests" => {
            for request in [
                request(
                    Some("checkOut"),
                    "POST",
                    Some("/stays/{id}/checkout"),
                    Some(200),
                ),
                request(None, "a method of a client", None, Some(404)),
                request(Some("find"), "GET", Some("/stays/{id}"), Some(500)),
                request(Some("find"), "GET", Some("/stays/{id}"), None),
            ] {
                controller(port).record(&request)?;
            }
        }
        "messages" => {
            let message = Message {
                started_at: at(1_766_685_600_123),
                duration: Duration::from_millis(48),
                operation: Some("Hello"),
                is_failed: false,
                opened_trace: Some(OpenedTrace {
                    trace_id: "4bf92f3577b34da6a3ce929d0e0e4736".to_string(),
                    span_id: "00f067aa0ba902b7".to_string(),
                }),
            };

            controller(port).record_message(&message)?;
            controller(port).record_message(&Message {
                operation: None,
                is_failed: true,
                opened_trace: None,
                ..message
            })?;
            controller(port).count_sessions(&SessionsChanged {
                time: at(1_766_685_600_123),
                by: -1,
            })?;
        }
        "calls" => {
            for (operation, status) in [
                (Some("Find"), Some("OK")),
                (Some("Find"), Some("NOT_FOUND")),
                (Some("Find"), Some("INTERNAL")),
                (Some("Find"), None),
                (None, Some("UNIMPLEMENTED")),
            ] {
                controller(port).record_call(&Call {
                    started_at: at(1_766_685_600_123),
                    duration: Duration::from_millis(48),
                    operation,
                    method: operation.map(|name| format!("sample.v1.Stays/{name}")),
                    status,
                    trace_id: "4bf92f3577b34da6a3ce929d0e0e4736".to_string(),
                    span_id: "00f067aa0ba902b7".to_string(),
                    parent_span_id: None,
                })?;
            }
        }
        "one request" => {
            controller(port).record(&request(None, "GET", None, Some(404)))?;
        }
        "active requests" => {
            let request = |method: &str| ActiveRequest {
                time: at(1_766_685_600_123),
                operation: "find",
                method: method.to_string(),
            };

            controller(port).begin(&request("GET"))?;
            controller(port).begin(&request("a method of a client"))?;
            controller(port).end(&request("GET"))?;
        }
        "early request" => controller(port).record(&Request {
            started_at: UNIX_EPOCH - Duration::from_secs(1),
            ..request(Some("find"), "GET", Some("/stays/{id}"), Some(200))
        })?,
        "events" => {
            let event = |position, milliseconds, text: &str| Event {
                time: at(milliseconds),
                id: format!("id-{}", position - 1203),
                position,
                text: text.to_string(),
            };
            let events = [
                event(1204, 1_766_685_600_123, FIRST_EVENT),
                event(1205, 1_766_685_601_000, SECOND_EVENT),
            ];

            tokio::task::block_in_place(|| port.send_events(&events)).map_err(|error| {
                let said = match &error {
                    ObservabilityError::Events {
                        is_refused: false,
                        retry_after,
                        ..
                    } => format!("try again after {} ms", retry_after.as_millis()),
                    _ => "refused".to_string(),
                };

                format!("the port says {said}: {}", chain_of(&error))
            })?;
        }
        "flood" => {
            for number in 0..3_000 {
                let attributes = Attributes::from([("number", AttributeValue::Integer(number))]);
                port.trace(&span(None, attributes))?;
            }
        }
        "combinations" => {
            for number in 0..2_100 {
                port.measure(&Measurement {
                    attributes: Attributes::from([("number", AttributeValue::Integer(number))]),
                    ..duration(at(0), 1.0)
                })?;
            }
        }
        "wrong trace id" => port.trace(&Span {
            trace_id: "4BF92F3577B34DA6A3CE929D0E0E4736".to_string(),
            ..span(None, Attributes::new())
        })?,
        "wrong span id" => port.trace(&Span {
            span_id: "0000000000000000".to_string(),
            ..span(None, Attributes::new())
        })?,
        "wrong parent" => port.trace(&span(Some("b7ad".to_string()), Attributes::new()))?,
        "requests after the stop" => {
            run("requests", port)?;
            port.close()?;
            run("requests", port)?;
        }
        "requests and a pause" => {
            run("requests", port)?;
            std::thread::sleep(Duration::from_millis(2_500));
        }
        _ => {}
    }

    Ok(())
}

fn open(
    place: &str,
    time_limit: &str,
) -> Result<Arc<dyn Observability>, Box<dyn std::error::Error>> {
    let (service, version) = ("memo".to_string(), "1.4.0".to_string());

    if time_limit.is_empty() {
        return Ok(Arc::new(ObservabilityDirectory::new(
            ObservabilityDirectoryConfig {
                path: place.into(),
                service,
                version,
            },
        )?));
    }

    Ok(Arc::new(ObservabilityCollector::new(
        ObservabilityCollectorConfig {
            url: place.to_string(),
            service,
            version,
            time_limit: Duration::from_millis(time_limit.parse()?),
        },
    )?))
}

fn close_in_time(
    port: &Arc<dyn Observability>,
    time_limit: &str,
) -> Result<(), Box<dyn std::error::Error>> {
    let started = Instant::now();
    port.close()?;

    if time_limit.is_empty() {
        return Ok(());
    }

    let took = started.elapsed();
    let longest = Duration::from_millis(time_limit.parse()?);
    if took > longest + Duration::from_secs(1) {
        return Err(format!("the stop took {took:?} with a timeLimit of {longest:?}").into());
    }

    Ok(())
}

#[tokio::main]
async fn main() {
    let arguments: Vec<String> = std::env::args().collect();
    let finished = open(&arguments[2], &arguments[3]).and_then(|port| {
        let finished = run(&arguments[1], &port);

        close_in_time(&port, &arguments[3])?;

        finished
    });

    if let Err(error) = finished {
        eprintln!("{}", chain_of(&*error));
        std::process::exit(1);
    }
}

fn chain_of(error: &dyn std::error::Error) -> String {
    match error.source() {
        Some(source) => format!("{error}: {}", chain_of(source)),
        None => error.to_string(),
    }
}
