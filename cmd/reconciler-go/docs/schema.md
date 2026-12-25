# reconciler-go Configuration

Emits the reconcilers of one Go program from the block reconcilers of controllers.yaml. A reconciler compares what a program wants with what exists and writes the difference. A program without Kubernetes gets a loop with the standard library, and a program with Kubernetes gets reconcilers for controller-runtime.

> Full OpenAPI specification: [spec.openapi.yaml](../spec.openapi.yaml)

## Fields

