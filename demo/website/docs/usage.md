# website

The demo program website is an operator, a program that keeps objects of
Kubernetes in the state that another object describes. `hexagonal-go` writes
main and the driver `internal/driver/operatordriver`, and `reconciler-go` writes
the reconcilers.

A person writes `controllers.yaml`, `wiring.yaml`, the type in
`internal/types/v1types` and `internal/controller/reconcilercontroller/website.go`.

| Flag | Default | Meaning |
|---|---|---|
| `--health-addr` | `0.0.0.0:8081` | address of `/healthz` and `/readyz` |
| `--metrics-addr` | `0.0.0.0:8080` | address of `/metrics` |
| `--namespace` | empty | the one namespace to watch, and an empty text means all |
| `--leader-election` | `false` | only one copy of the program works at a time |

The program finds the API server through the file in `KUBECONFIG`, or through the
service account of its pod.
