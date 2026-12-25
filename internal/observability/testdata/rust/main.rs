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
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use sample::adapter::observability_directory::{
    ObservabilityDirectory, ObservabilityDirectoryConfig,
};
use sample::controller::{
    ObservabilityController, ObservabilityControllerImpl, ObservabilityControllerPorts,
};
use sample::port::observability::Observability;
use sample::types::observability::{
    AttributeValue, Attributes, Instrument, Measurement, Request, Span,
};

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
    status: u16,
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
                request(Some("checkOut"), "POST", Some("/stays/{id}/checkout"), 200),
                request(None, "a method of a client", None, 404),
                request(Some("find"), "GET", Some("/stays/{id}"), 500),
            ] {
                controller(port).record(&request)?;
            }
        }
        "early request" => controller(port).record(&Request {
            started_at: UNIX_EPOCH - Duration::from_secs(1),
            ..request(Some("find"), "GET", Some("/stays/{id}"), 200)
        })?,
        _ => {}
    }

    Ok(())
}

fn main() {
    let arguments: Vec<String> = std::env::args().collect();
    let config = ObservabilityDirectoryConfig {
        path: arguments[2].clone(),
        service: "golden".to_string(),
        version: "1.4.0".to_string(),
    };
    let finished = ObservabilityDirectory::new(config)
        .map_err(Into::into)
        .and_then(|port| {
            let port: Arc<dyn Observability> = Arc::new(port);

            run(&arguments[1], &port)
        });

    if let Err(error) = finished {
        let mut text = error.to_string();
        let mut cause = error.source();
        while let Some(deeper) = cause {
            text = format!("{text}: {deeper}");
            cause = deeper.source();
        }
        eprintln!("{text}");
        std::process::exit(1);
    }
}
