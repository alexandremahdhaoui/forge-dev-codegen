# chart-gen

chart-gen emits a Helm chart for one crate. chart-gen reads the config
schema hexagonal-rust writes and the cell manifests, so nothing about the
chart is spelled by hand.

The chart is a cell at `<crate>/chart` with its own `forge-dev.yaml`.

```yaml
name: songe-hello
kind: chart
version: 0.1.0
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/chart-gen
openapi:
  specPath: ../zz_generated_config_spec.yaml
```

chart-gen reads the crate root `forge-dev.yaml` for the name, the version,
the description, `layout.cells` and `wiring.specPath`. chart-gen reads the
wiring file for the binary and `src/<cell>/zz_generated_cell.yaml` for every
listed cell. A missing root `forge-dev.yaml`, a missing manifest or a listed
cell with none is refused by name.

chart-gen emits these files, relative to the cell.

| File | Holds |
|---|---|
| `Chart.yaml` | the root name and description, the root version as both `version` and `appVersion` |
| `values.yaml` | `image.repository` set to the binary, then one key set to its default for each config key that carries no `x-secret`, plus `secret_name` when a key carries `x-secret` |
| `templates/zz_generated_deployment.yaml` | one Deployment, one replica, one env entry per config key named by its `x-env`, one container port per enabled driver with a protocol |
| `templates/zz_generated_service.yaml` | one Service with one port per enabled driver with a protocol. Absent when no driver carries one, and renders nothing when every such driver is off |

The key `configFile` gets no value and no env entry, because every value of a
container comes from an environment variable. A key with `x-general: true` that
the command `serve` does not read, such as `homeDir`, gets none either.

A config key marked `x-secret: true` holds a secret value. The env entry
of a secret key reads it with `valueFrom.secretKeyRef` from the Kubernetes
Secret that `.Values.secret_name` names, under a Secret key spelled like the
config key. `secret_name` has no default. The render fails naming
`secret_name` while nobody sets it and an env entry that reads a secret
key renders. A secret key gets no `values.yaml` entry
of its own, and the chart never renders a secret value. A person writes the
Secret into the cluster once by hand. chart-gen refuses by name a config key
that carries `x-secret` and a default, because git holds no secret.

A config key that carries `x-required-when` waits on a port choice. Its env
entry renders inside a Helm `if` that compares the choice key to the adapter
name in `equals`. While the choice names another adapter, the render never
reads the waiting key, never renders its `secretKeyRef` and needs no
`secret_name` for it. chart-gen refuses by name a waiting key whose choice
the config spec does not declare.

A container port and a service port read the text after the last colon of
`.Values.<driver>_addr` at template time. hexagonal-rust's config key rule
composes the key from the driver name and the field `addr`, so the chart and
the config schema spell it one way. A driver whose key the schema lacks is
refused by name. A port that is not an integer above zero fails the render
naming the key. A loopback host, `127.0.0.0/8`, `localhost` or `[::1]`,
fails the render naming the key, since nothing outside the pod reaches a
loopback host.

A port renders only when `.Values.driver_<driver>` is on, in the Service and
in the container alike, and the render never reads the addr of a driver that
is off. The same config key rule spells that flag key. A driver whose flag key
the schema lacks is refused by name.

Every object carries `app.kubernetes.io/name` equal to `.Chart.Name` and
nothing else. No ingress, no configmap, no secret, no helpers, no notes.
