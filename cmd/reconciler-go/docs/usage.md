# reconciler-go

reconciler-go is a forge-dev generator that writes the reconcilers of one Go
program. A reconciler compares what the program wants with what exists and
writes the difference. A person writes only the functions that say what the
program wants.

The generator reads the block `reconcilers` of `controllers.yaml`. A program
without Kubernetes gets a loop with the standard library of Go. A program with
Kubernetes gets reconcilers for the library controller-runtime.

## Cell

The cell is the directory `internal/controller/reconcilercontroller` of the
program and holds all its reconcilers. The generator refuses a cell in any other
directory. The file `forge-dev.yaml` in the cell carries the name of the program
and names `controllers.yaml` under `wiring.specPath`.

```yaml
name: parking
kind: reconciler
language: go
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/reconciler-go
wiring:
  specPath: ../../../controllers.yaml
```

| Path | Holds | Written by |
|---|---|---|
| `go.mod` | the name of the Go module | a person |
| `controllers.yaml` | the block `reconcilers` | a person |
| `config/crd/*.yaml` | one CustomResourceDefinition for each own Kubernetes kind | controller-gen |
| `internal/types/VERSIONtypes` | the types of the own Kubernetes kinds, such as `v1alpha1types` | a person |
| `internal/types/PROGRAMtypes` | the types of a program without Kubernetes, such as `parkingtypes` | a person |
| `internal/controller/reconcilercontroller/*.go` | the functions of the reconcilers | a person |
| `internal/controller/reconcilercontroller/zz_generated.*` | the reconcilers | reconciler-go |

`hexagonal-go` writes the driver `internal/driver/operatordriver` and main for a
program with Kubernetes. A program without Kubernetes still needs a main that a
person writes.

## Program without Kubernetes

```yaml
reconcilers:
  - name: Parking
    watches:
      - name: sensor
        type: Reading
      - name: closure
        type: Closure
    manages:
      - kind: value
        type: Display
```

`watches` lists the inputs that can start a run. `manages` names the one value
that the program writes. The types `Reading`, `Closure` and `Display` come from
the package `internal/types/parkingtypes`.

A person writes the type `Parking` with these functions:

| Function | Answer |
|---|---|
| `sensorArrived(parkingtypes.Reading) bool` | true when the input needs a new run |
| `closureArrived(parkingtypes.Closure) bool` | true when the input needs a new run |
| `wantedDisplay() (parkingtypes.Display, error)` | the value that the program wants |
| `writeDisplay(context.Context, parkingtypes.Display) error` | an error when the write failed |

The generated type `ParkingReconciler` holds a `*Parking`, one channel for each
input and a logger. `Start` blocks until the context ends. The first run starts
at once.

One lock protects the functions `sensorArrived`, `closureArrived` and
`wantedDisplay`. `writeDisplay` runs without the lock, so a slow write never
blocks an input. Many inputs during one run start exactly one more run.

## Program with Kubernetes

```yaml
reconcilers:
  - object: Website
    manages:
      - kind: labels
        owns:
          - pattern: ^tier\.example\.org/.+$
      - kind: object
        apiVersion: v1
        object: ConfigMap
      - kind: object
        apiVersion: apps/v1
        object: Deployment
```

`object` names an own Kubernetes kind. `manages` lists what the reconciler
writes, in the order of the work. The kind `labels` means labels on the object
itself. The kind `object` means child objects, and Kubernetes deletes a child
object together with its owner.

A person writes one function for each entry on the generated type
`WebsiteReconciler`:

| Entry | Function |
|---|---|
| `kind: labels` | `wantedLabels(context.Context, *v1types.Website) (map[string]string, error)` |
| `object: ConfigMap` | `wantedConfigMaps(context.Context, *v1types.Website) ([]*applycorev1.ConfigMapApplyConfiguration, error)` |
| `object: Deployment` | `wantedDeployments(context.Context, *v1types.Website) ([]*applyappsv1.DeploymentApplyConfiguration, error)` |

The generated code compares, creates, updates and deletes. One run writes at
most one change, and the change starts the next run. The reconciler never
touches an object that belongs to somebody else.

A child object always gets the namespace of its owner. The run ends with an error
and writes no child when a function returns two objects with the same name, an
object without a name or an object with another namespace.

The type `Website` needs the field `Status.Conditions` and the marker
`+kubebuilder:subresource:status`. The reconciler writes the condition `Ready`
there, with the state as the reason. Conditions of other programs stay. When
another program changes the object during the run, the API server refuses the
write to the status and the reconciler runs again. A write to the status starts
no run.

The generated markers `+kubebuilder:rbac` carry the access rights, and
controller-gen turns the markers into a ClusterRole.

### Labels

`owns` lists regular expressions. A label that matches belongs to the
reconciler, so the reconciler removes the label when `wantedLabels` no longer
returns it. All other labels stay.

A generated test calls `wantedLabels` with every file `testdata/<plural>/*.yaml`
of the cell. The test fails when a wanted label matches no pattern.

Remove a pattern in two releases. The first release returns no label for the
pattern, so the reconciler removes the old labels. The second release removes
the pattern.

## States and waiting

Every run counts its state in the metric `reconciler_states_total`.

| State | Meaning |
|---|---|
| `Correct` | nothing to write |
| `Missing` | a wanted label or object did not exist, Kubernetes only |
| `Outdated` | an existing value differs from the wanted value |
| `Unwanted` | an own label or object is no longer wanted, Kubernetes only |
| `Waiting` | the program needs something that does not exist yet |
| `Unknown` | an error prevented the comparison |

A function returns the error `Wait` with a reason and a duration when something
is not ready yet. The next run starts after this duration or with the next
input. Any other error starts a new run after 5 milliseconds, and the wait
doubles with each failure up to 1000 seconds.

A program without Kubernetes writes the metric in the text format of Prometheus
with `WriteMetrics`. A program with Kubernetes uses the metrics server of
controller-runtime.

## Every state is handled

The reconciler of a Kubernetes object handles each state in one `switch`. The
linter `exhaustive` names a state that a `switch` forgets, also in the functions
that a person writes. forge-lint refuses a program with a
reconciler that has no test stage for this linter, and the document of
[forge-lint](../../forge-lint/docs/usage.md) shows the setting.

## Refusals

Each message about `controllers.yaml` starts with the file, the line and the
column, and ends with the repair. reconciler-go reports all mistakes of
`controllers.yaml` in one answer.

- an unknown key, a key written twice or a missing key
- a kind that does not fit, such as `labels` in a program without Kubernetes
- two reconcilers for one object
- both forms in one file
- an input with the name of its reconciler
- a child kind that stands outside of every namespace, such as `ClusterRole`
- a pattern that matches only a part of a label
- a pattern with a dot that has no backslash
- a pattern that matches no valid label
- a pattern that owns labels without a domain, labels of Kubernetes itself or labels of several domains
- a pattern that Go and Rust read in different ways
- a pattern that repeats another pattern of the same list or lies inside another one
- an own kind without a CustomResourceDefinition, without the subresource `status`, with several versions or with the scope `Cluster`

The Go compiler reports a child kind that does not exist, because the generated
code imports the kind.
