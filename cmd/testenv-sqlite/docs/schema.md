# testenv-sqlite Configuration

Creates one sqlite file for each named domain of a controllers.yaml, with the tables that the sqlite adapter of hexagonal-rust opens, seeded from the vectors file.

> Full OpenAPI specification: [spec.openapi.yaml](../spec.openapi.yaml)

## Fields

### `keep`

- **Type:** `boolean`
- **Required:** No
- **Description:** Keep the database files after the test. They leave managedResources so the orchestrator never deletes them.

### `pathEnv`

- **Type:** `map[string]string`
- **Required:** No
- **Description:** The environment variable that carries the path of each file, by the name of the domain. A domain without an entry uses STORAGE_<UPPER>_PATH. The program that opens the file owns its config keys, so its stage gives the name.

### `seed`

- **Type:** `string`
- **Required:** No
- **Description:** Path to a vectors file. Every case whose operation starts with create and carries a controllerReply is inserted into the store the reply belongs to.

### `specPath`

- **Type:** `string`
- **Required:** Yes
- **Description:** Path to the controllers.yaml whose block stores declares the stores. A relative path starts at the root of the project.

### `storage`

- **Type:** `array of string`
- **Required:** Yes
- **Description:** Names of the domains that get a database, such as hotel. Each becomes one file in the directory of the test environment, such as hotel.db, with the tables of all stores of the domain.

