# generated-drift

Fail a repo when the code its generators wrote is no longer the code they would write.

## Why

A committed generated file gets old when somebody changes its spec or its generator and does not commit the new file. Every other test still passes, because the old file still compiles.

This engine runs `forge build` and compares the files that git shows before the build with the files after it. Forge runs every generator in every build. Forge reuses the result of an engine only when this engine declares the capability `incremental`, and a generator must not declare it. An engine that declares `incremental` and writes committed files can therefore hide an old file from this comparison.

## Use

```yaml
test:
  - name: generated
    runner: forge://github.com/alexandremahdhaoui/forge-dev-codegen/cmd/generated-drift
    spec: {}
```

## Which forge rebuilds

The engine runs the forge that stands first on your PATH, whatever its version is. This forge writes the files of your repository in every other build, so the engine must ask the same forge.

The version of forge in go.mod of this repository has no influence on the rebuild. The repositories of one release get their tags together, so go.mod can only name the forge of the release before. The engine never reads forge.yaml and leaves this file to the forge program, so a new key of a newer forge does not stop the engine.

The log of every run and a failing report name the forge with its path and its version. Compare this version with the output of `forge version` when the report names files that you did not expect. Two forge programs on one machine can write different files.

The engine fails when the PATH holds no forge. It never downloads one, because a downloaded forge could be another one than yours.

An engine that go built inside a Go workspace with a checkout of forge runs `go run github.com/alexandremahdhaoui/forge/cmd/forge` instead. The repository under test must then sit in the same Go workspace. The same happens with `FORGE_RUN_LOCAL_ENABLED=true` in a Go workspace that contains forge.

The engine asks forge for its version in an empty directory and hides `GIT_DIR` and `GIT_WORK_TREE`. A forge that was built without a version answers `dev` there. Inside a repository the same forge would answer the last tag of this repository.

A second run of this engine in the same repository fails at once with a message while the first run works. Without this rule the second run could compare with files that the first run has just written, and pass.

The engine does not notice a separate `forge build` in the same repository. Do not start one while this engine runs, because the comparison could read a file that the other build has not finished.

## Output

A passing repo returns no findings. A failing repo names the forge that ran the build, every path, what happened to it, and what to do about it.

| Change | It means | Remedy |
|---|---|---|
| rewritten | the build wrote different bytes over a file git shows | read the new bytes and commit them |
| written | the build created a file the repo neither tracks nor ignores | add it to `.gitignore`, or commit it |
| removed | the build deleted a file git shows | drop it from git |

The comparison is by content, so a file already edited when the gate started is reported only when the build writes over it.

The build already wrote those files, so they sit in the tree when the gate fails. Nothing puts the old files back. Read the new files with `git diff` instead of a second run. A second run compares with the files of the first run and passes, although nobody has committed them. The same happens after a run that somebody stopped, because its `forge build` can still write the files.

## Next

- [schema.md](schema.md)
