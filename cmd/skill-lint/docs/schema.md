# skill-lint Configuration

Fails when a skill names a directory, an engine, a port kind or a key that the code does not have.

> Full OpenAPI specification: [spec.openapi.yaml](../spec.openapi.yaml)

## Fields

### `namesOfOtherRepositories`

- **Type:** `array of string`
- **Required:** No
- **Description:** Names that the skills use and that forge-dev-codegen does not know, for example an engine of forge or a command of forge

### `rootDir`

- **Type:** `string`
- **Required:** No
- **Description:** Directory that holds the directory skills (default is current directory)

