# demo-parking

The demo program parking shows a reconciler without Kubernetes. The program
reads one line for each change and writes the free places of each open level.

```sh
go run ./src/bin/parking
```

| Line | Meaning |
|---|---|
| `north 12 taken` | a car stands on place 12 of the level north |
| `north 12 free` | place 12 of the level north is free |
| `north closed` | nobody can use the level north |
| `north open` | drivers can use the level north again |

A person writes `parking.go`, and reconciler-go writes every file with the name
`zz_generated`.
