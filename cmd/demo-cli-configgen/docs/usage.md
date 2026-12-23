# demo-cli-configgen

This cli proves that `configgen-gen` writes a config loader from the Spec
schema of an OpenAPI document.

```sh
DEMO_CLI_CONFIGGEN_TOKEN=secret demo-cli-configgen config --greeting=yo
```

The command `config` resolves the keys of the Spec schema and prints them
as sorted JSON. The unit stage runs the built binary.
