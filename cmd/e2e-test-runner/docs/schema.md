# e2e-test-runner Configuration

Plays the declared end to end cases of a command line tool. Each case runs the real program in its own sandbox.

> Full OpenAPI specification: [spec.openapi.yaml](../spec.openapi.yaml)

## Fields

### `binary`

- **Type:** `string`
- **Required:** Yes
- **Description:** The path of the program that the cases start. A build step of forge.yaml builds the program before the stage.

### `cases`

- **Type:** `string`
- **Required:** Yes
- **Description:** The path of the cases, such as e2e/cases.yaml. The project of the tool is the directory above the directory of this file.

### `expect`

- **Type:** ``
- **Required:** Yes

### `stepLimit`

- **Type:** ``
- **Required:** Yes

