# e2e-test-runner Configuration

Plays the declared end to end cases of a command line tool. Each case runs the real program in its own sandbox.

> Full OpenAPI specification: [spec.openapi.yaml](../spec.openapi.yaml)

## Fields

### `binary`

- **Type:** `string`
- **Required:** No
- **Description:** The path of the program that the key run of a case starts. A build step of forge.yaml builds the program before the stage. Cases with a run need this key.

### `cases`

- **Type:** `string`
- **Required:** Yes
- **Description:** The path of the cases, such as e2e/cases.yaml. The project of the tool is the directory above the directory of this file.

### `expect`

- **Type:** ``
- **Required:** Yes

### `repeatPause`

- **Type:** ``
- **Required:** No

### `stepLimit`

- **Type:** ``
- **Required:** Yes

### `targets`

- **Type:** `map[string]Target`
- **Required:** No
- **Description:** The servers that the key call of a step asks. Each name is a variable of the test environment that holds an address, such as 127.0.0.1:8080. Cases with a call need this key.

