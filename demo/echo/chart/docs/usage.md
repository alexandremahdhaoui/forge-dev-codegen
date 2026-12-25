# echo chart

`chart-gen` writes this Helm chart from `demo/echo/spec.openapi.yaml`.

```sh
helm template echo demo/echo/chart --set secret_name=echo-room
```

The Kubernetes Secret `echo-room` holds the room key under the name `roomKey`.
