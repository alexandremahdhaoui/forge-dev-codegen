# echo Configuration

The Helm chart of the demo server echo, generated from the document of its config.

> Full OpenAPI specification: [spec.openapi.yaml](../spec.openapi.yaml)

## Fields

### `gameAddr`

- **Type:** `string`
- **Required:** No
- **Description:** Address on which the server waits for datagrams.

### `greeting`

- **Type:** `string`
- **Required:** No
- **Description:** Word at the start of each answer.

### `longestDatagram`

- **Type:** `integer`
- **Required:** No
- **Description:** Bytes that the server reads of one datagram.

### `roomKey`

- **Type:** `string`
- **Required:** Yes
- **Description:** Text at the start of each datagram that the server answers.

