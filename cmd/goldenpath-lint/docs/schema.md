# goldenpath-lint Configuration

Fails a repo when its layout departs from the hexagonal golden path for its language.

> Full OpenAPI specification: [spec.openapi.yaml](../spec.openapi.yaml)

## Fields

### `cratesOfEveryLayer`

- **Type:** `array of string`
- **Required:** No
- **Description:** Rust crates without input or output that every layer may use. The crates that the generated code uses in every layer are chrono, prost, serde, serde_json, thiserror and uuid, and they need no entry

### `layout`

- **Type:** `string`
- **Required:** Yes
- **Description:** The golden path layout to check, either go or rust. The older spelling rust-core-app still names the rust layout

### `rootDir`

- **Type:** `string`
- **Required:** No
- **Description:** Root directory of the repo to check (default is current directory)

