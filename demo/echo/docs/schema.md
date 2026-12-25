# echo Configuration

A Go server that answers each UDP datagram with a greeting. Its config loader and its Helm chart come from one document.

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

