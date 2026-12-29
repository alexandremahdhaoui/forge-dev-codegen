# chart-gen

`chart-gen` writes the Helm chart of one program in Go, Rust, Python or
TypeScript. A Helm chart is a set of templates that installs a program in
Kubernetes. `chart-gen` reads only the OpenAPI document of the config, which is
the same document that `configgen-gen` reads for the config loader.

The chart is a cell with its own `forge-dev.yaml`, usually in the directory
`chart` of the program. `name` is the name of the chart.

```yaml
name: arena
kind: chart
version: 0.1.0
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/chart-gen
openapi:
  specPath: ../spec.openapi.yaml
```

For a Rust program `hexagonal-rust` writes the document, so `specPath` is
`../zz_generated_config_spec.yaml`. For the other languages a person writes the
document.

```yaml
openapi: 3.0.3
info:
  title: arena
  description: The game server.
  version: 1.4.0
components:
  schemas:
    Spec:
      type: object
      required:
        - region
      properties:
        gameAddr:
          type: string
          default: ":7777"
          x-listen-protocol: UDP
        healthAddr:
          type: string
          default: 0.0.0.0:8081
          x-listen-protocol: TCP
        region:
          type: string
```

| Key of the document | Meaning in the chart |
|---|---|
| `info.title` | name of the program, which names the container and the image. The title equals `name` in the `forge-dev.yaml` of the program, because the variable of a setting without `x-env` starts with this name. hexagonal-rust writes `x-env` for each setting, so `envPrefix` of the wiring reaches the chart |
| `info.version` | version of the chart and tag of the image |
| `info.description` | description of the chart |

## Files

| File | Holds |
|---|---|
| `Chart.yaml` | name, description and version |
| `values.yaml` | `image.repository`, one entry for each setting without `x-secret`, and `secret_name` when a setting carries `x-secret` |
| `templates/zz_generated_deployment.yaml` | one Deployment with one replica, one environment variable for each setting and one container port for each address |
| `templates/zz_generated_service.yaml` | one Service with one port for each address. A document without an address gives no such file |

Every object carries the label `app.kubernetes.io/name` with the name of the
chart. `chart-gen` writes `values.yaml` again at each build, so a change by hand
in `values.yaml` is lost.

## Settings

| Setting | Entry in `values.yaml` | Environment variable |
|---|---|---|
| has a default | the default | always |
| stands in `required` | no value | always. Helm refuses a missing value by name |
| has no default and is not required | no value | only while the entry has a value |
| has a default that names another key, such as `{homeDir}/state` | no value | only while the entry has a value. The loader resolves the default |
| carries `x-required-when` | the default or no value | only while the choice holds the value in `equals` |
| carries `x-secret` | none | from the Kubernetes Secret |

Helm refuses a value of another type and names the setting. A text such as `1.10`
or `no` needs quotes in a values file, because YAML reads it as a number or a
boolean. A whole number of 2^53 or more needs quotes too, also in a setting with
`type: integer`. Helm also refuses `null` for a setting that has a default. Helm
reads a whole number with a zero at the start, such as `0010`, as an octal number,
so write `10`.

A list reaches the program as `a,b` and a map as `team=core,tier=one`. Helm
refuses an entry with a comma, an empty entry of a list and a number without
quotes. Helm merges a map of a user with the map in `values.yaml`.

Kubernetes replaces `$(NAME)` in the value of a variable. The chart writes each
dollar sign twice, so the program reads the text of the values file unchanged.

The setting with `format: config-file` never reaches the chart, because every
value of a container comes from an environment variable. For the same reason
`chart-gen` refuses a setting that is a list of objects. The chart of a tool with
commands holds only the settings that the command `serve` reads.

The generated `values.yaml` names the adapter `observability_collector`, also when
`wiring.yaml` has the default `observability_directory`. The files of a container are lost with the
container, so a server in Kubernetes sends its metrics and traces to a collector.
Helm refuses a missing `observability_collector_url` by name.

The chart writes no arguments for the container. An image whose program needs a
command must start the program with this command, for example with the entry
point `["arena", "serve"]`.

## Ports

`x-listen-protocol` marks an address on which the program listens. The value is
`TCP` or `UDP`. The address becomes a port of the container and of the Service.
The address of the health checks becomes a port of the container only.
A setting without the key gets no port.

The port is the number after the last colon of the address. Helm refuses an
address without a number above zero. Helm also refuses the hosts `localhost`,
`[::1]` and every host that starts with `127.`, because nothing outside the pod
reaches them.

The name of the port is the name of the setting in kebab case without `Addr`
at the end, so `gameAddr` gives `game`. Kubernetes takes at most 15 characters.
`chart-gen` refuses a longer name, two addresses with one port name and an
address whose default names another key.

A driver of a Rust program has the address `<driver>_addr` and the switch
`driver_<driver>`. The port of such an address exists only while the switch is
on. The Service disappears when no port is left.

## Health checks

Kubernetes asks the program on the setting `healthAddr`. The path `/healthz`
says whether the program lives, and `/readyz` says whether the program takes
requests. The status 200 means yes. Kubernetes starts a program again that gives
no good answer on `/healthz` three times.

`hexagonal-rust` writes the setting and both answers. In a document that a
person writes, the setting looks as in the example above, and the program
answers both paths. `chart-gen` refuses a program that listens on an address and
has no `healthAddr`. The port `health` belongs to the container and not to the
Service, because Kubernetes asks each container directly.

## Secrets

A setting with `x-secret: true` reads its value from the Kubernetes Secret that
`secret_name` names. The key in the Secret is the name of the setting. A person
creates the Secret in the cluster. Helm refuses a missing `secret_name` while the
program needs a secret. A secret that is not required reaches the program only
when `secret_name` is set and the Secret holds the key.

`chart-gen` refuses a secret with a default, because git holds no secret.
