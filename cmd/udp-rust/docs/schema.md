# udp-rust Configuration

Emits a UDP driver or a UDP client of one Rust program from a proto document. A cell in src/driver becomes a server that calls the controllers of the program and sends their events to each open session. A cell in src/adapter becomes a client for another program.

> Full OpenAPI specification: [spec.openapi.yaml](../spec.openapi.yaml)

## Fields

