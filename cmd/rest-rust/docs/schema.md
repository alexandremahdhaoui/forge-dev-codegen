# rest-rust Configuration

Emits a REST driver or a REST client of one Rust program from an OpenAPI document. A cell in src/driver becomes a server with axum that calls the controllers of the program. A cell in src/adapter becomes a client with reqwest for another program.

> Full OpenAPI specification: [spec.openapi.yaml](../spec.openapi.yaml)

## Fields

