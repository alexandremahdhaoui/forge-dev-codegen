# demo-cli-configgen Configuration

A cli whose config loader comes from its own Spec schema through configgen-gen. The living proof of spec-driven config.

> Full OpenAPI specification: [spec.openapi.yaml](../spec.openapi.yaml)

## Fields

### `count`

- **Type:** `integer`
- **Required:** No
- **Description:** How many times to greet.

### `greeting`

- **Type:** `string`
- **Required:** No
- **Description:** The greeting to answer with.

### `shutdownTimeout`

- **Type:** `string`
- **Required:** No
- **Description:** How long to wait before giving up.

### `token`

- **Type:** `string`
- **Required:** Yes
- **Description:** The secret nothing defaults.

### `verbose`

- **Type:** `boolean`
- **Required:** No
- **Description:** Chatty mode.

