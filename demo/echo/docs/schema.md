# echo Configuration

A Go server that answers each UDP datagram with a greeting. Its config loader and its Helm chart come from one document.

> Full OpenAPI specification: [spec.openapi.yaml](../spec.openapi.yaml)

## Fields

### `blocked`

- **Type:** `array of string`
- **Required:** No
- **Description:** Names that get no answer.

### `configFile`

- **Type:** `string`
- **Required:** No
- **Description:** File that holds values for the settings.

### `gameAddr`

- **Type:** `string`
- **Required:** No
- **Description:** Address on which the server waits for datagrams.

### `greeting`

- **Type:** `string`
- **Required:** No
- **Description:** Word at the start of each answer.

### `healthAddr`

- **Type:** `string`
- **Required:** No
- **Description:** Address of the health checks /healthz and /readyz.

### `homeDir`

- **Type:** `string`
- **Required:** No
- **Description:** Home directory of the user.

### `longestDatagram`

- **Type:** `integer`
- **Required:** No
- **Description:** Bytes that the server reads of one datagram.

### `roomKey`

- **Type:** `string`
- **Required:** Yes
- **Description:** Text at the start of each datagram that the server answers.

### `titles`

- **Type:** `map[string]string`
- **Required:** No
- **Description:** Title that stands before a name.

### `voice`

- **Type:** `string (enum)`
- **Required:** No
- **Description:** Way to write the answer. A loud answer has only capital letters.

