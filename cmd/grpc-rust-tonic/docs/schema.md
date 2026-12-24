# grpc-rust-tonic Configuration

Emits a gRPC driver or a gRPC client of one Rust program from a proto document. A cell in src/driver becomes a server with tonic that calls the controllers of the program. A cell in src/adapter becomes a client for another program.

> Full OpenAPI specification: [spec.openapi.yaml](../spec.openapi.yaml)

## Fields

