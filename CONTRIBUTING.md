# Contributing

Thanks for your interest in LazySquid!

## Build and run

```bash
go build -o lazysquid .
go test ./...
```

Localhost mode requires root (log and ACL access); remote mode with a valid
`~/.config/lazysquid/servers.yaml` runs unprivileged. See the README for
details.

## Checks

Before opening a pull request, make sure these pass:

```bash
gofmt -l .      # must print nothing
go vet ./...
go test ./...
```

CI also runs `go test ./... -race` on Linux.

## Commit style

Use Conventional Commits in English with a short scope, for example:

```
fix(app): re-anchor the logs viewport only when it was following the tail
docs(app): describe the gridLayout row budget accurately
```

Keep commits focused and reviewable, with tests and docs alongside the
behavior they cover.
