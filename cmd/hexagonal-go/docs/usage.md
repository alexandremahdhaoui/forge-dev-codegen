# hexagonal-go

`hexagonal-go` writes everything around the decisions of one Go program. A
person writes the methods of the controllers and one file for each function of
an adapter.

The generator reads `controllers.yaml`, `wiring.yaml` and the manifest of the
cell `internal/driver/clidriver`. The manifest is the file
`zz_generated_cell.yaml`, in which `cli-go` lists the commands.

## Cell

The cell is the root of the program, the directory of `go.mod`.

```yaml
name: desk
kind: hexagonal
version: 0.1.0
description: Keep notes in files
language: go
generator: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/hexagonal-go
configGenerator:
  engine: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/configgen-gen
  outputDir: cmd/desk
wiring:
  specPath: ./wiring.yaml
generate:
  packageName: main
layout:
  cells:
    - driver/clidriver
```

`outputDir` is the directory of main, `cmd/` with the name of the binary.

| Path | Holds | Written by |
|---|---|---|
| `controllers.yaml` | settings, types, ports, controllers and errors | a person |
| `wiring.yaml` | the name of the binary and the default adapter of a port | a person |
| `internal/controller/NAMEcontroller/*.go` | the methods of the controller | a person |
| `internal/adapter/PORTadapter/*.go` | one file for each function of an adapter | a person |
| `internal/types/BINARYtypes` | the types and the errors | hexagonal-go |
| `internal/types/runtypes` | the requests of the port kinds | hexagonal-go |
| `internal/adapter/runadapter` | the adapters of the port kinds | hexagonal-go |
| `internal/controller/changescontroller` | the list of changes | hexagonal-go |
| `internal/util/texts` | functions that make a text safe to print | hexagonal-go |
| `cmd/BINARY/zz_generated.main.go` | main | hexagonal-go |
| `cmd/BINARY/zz_generated.config.go` | one config loader for each command | configgen-gen |

## Controller

```yaml
types:
  Greeting:
    host: string
    name: string
  Guest:
    name: string
controllers:
  Greeting:
    ports:
      - kind: runConcreteFunctions
        name: Machine
        adapters:
          - system
        spec:
          methods:
            - name: hostName
              answers: string
    methods:
      greet:
        input: Guest
        answer: Greeting
```

The package `greetingcontroller` gets the interface `Controller`, the struct
`controller` with the field `machine` and the function `New`. A person writes
the method in a file of any name:

```go
func (c *controller) Greet(ctx context.Context, input hellotypes.Guest) (hellotypes.Greeting, error) {
	host, err := c.machine.HostName(ctx)
	if err != nil {
		return hellotypes.Greeting{}, fmt.Errorf("naming the machine: %w", err)
	}

	return hellotypes.Greeting{Host: host, Name: input.Name}, nil
}
```

`New` returns the interface, so a missing method does not compile.

A method with `changes: true` gets the argument `changes`. The method adds each
change to the list, and the generated code performs the list after the answer
of the user.

## Adapter

The kind `runConcreteFunctions` declares the functions of an adapter. The
adapter `system` of the port `Machine` has these files in
`internal/adapter/machineadapter`:

| File | Holds |
|---|---|
| `system.go` | `type system struct` |
| `system_open.go` | `func openSystem(ctx context.Context, config SystemConfig) (*system, error)` |
| `system_host_name.go` | `func systemHostName(ctx context.Context, adapter *system) (string, error)` |

The generator names every missing file with its signature in one refusal. An
adapter with `target` compiles for one system. Its files start with the line
`//go:build linux`, `//go:build darwin` or `//go:build windows`, and the adapter
answers an error on every other system.

## Port kinds

A port kind is an adapter that the generator writes completely.

| Kind | Setting | Does |
|---|---|---|
| `readFile` | `directory` | reads one file below the directory |
| `writeFile` | `directory` | writes one file below the directory, or none after a failure |
| `runProgram` | `program` | starts the program after the files are written |
| `callEngineTool` | `directory` | starts an engine in the directory and calls one tool through the protocol MCP |

```yaml
settings:
  noteDir:
    type: string
    format: directory
    default: "{homeDir}/notes"
    description: Directory that holds the notes
types:
  Title:
    title: string
controllers:
  Note:
    ports:
      - kind: readFile
        spec:
          directory: noteDir
      - kind: writeFile
        spec:
          directory: noteDir
    methods:
      write:
        input: Title
        changes: true
```

All files of one run change together. When a run stops in the middle, the next
command that changes something puts every file back before it starts.

`readFile` and `writeFile` need the library `golang.org/x/sys`, and
`callEngineTool` needs `github.com/modelcontextprotocol/go-sdk`. Every program
needs `gopkg.in/yaml.v3` for its config file. The generator names a missing
library of a port kind.

## Mocks

Mocks come from mockery. The file `.mockery.yaml` stands at the root:

```yaml
all: true
dir: internal/mocks/{{.SrcPackageName}}mock
filename: "zz_generated.{{.InterfaceName}}.go"
formatter: goimports
packages:
  example.org/desk/internal:
    config:
      recursive: true
template: testify
```

## What it refuses

- the blocks `stores` and `login` and the key `stream`, because no generator
  writes a server in Go
- a port without a kind
- a port kind without Go code
- a file of an adapter that is missing or has another signature
- a method or an adapter whose file name Go would read as a system or as a test
- two names that give one name in Go
