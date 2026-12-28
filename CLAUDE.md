# CLAUDE.md

Copper's core toolkit: the Go module `github.com/gocopper/copper`, imported by apps and by the
sibling repos `cli`, `pkg` and `gocopper.dev`. It is a library; it has no app of its own to run.

```lifecycle
vcs: jj
main: main
check: ./scripts/check.sh
merge: ./scripts/merge.sh
github: gocopper/copper
merge_method: squash
```

## Layout

- `app.go`, `flags.go`, `wire.go`: the `App` container and its `-config` and `-set` flags.
- `chttp`: server, routing, middleware, JSON and HTML responses. `chttp/chttptest`: test helpers.
- `csql`: connection, `Querier`, transactions, migrations. `csql/qb`: column-list helpers.
- `cconfig` (TOML config), `clogger` (logging), `cerrors` (tagged errors), `clifecycle`
  (background work and shutdown), `cmetrics` (metrics).

## Build and test

- `./scripts/check.sh` builds, vets and tests. One package: `go test ./csql/...`.
- Run one check at a time on a machine: `TestServer_Run` always uses port 8999, so two clash.
- `./scripts/signals.sh` prints downloads, stars, issues and pull requests from GitHub.
- `./scripts/seen-build.sh main|published` writes the commit people get there to `build/` for Try.
- `check.sh` skips three `chttp` HTML tests that already fail on main; the script says why.
- `csql` needs cgo and a C compiler for SQLite; no database server is needed.
- `make test` writes its coverage to one file in `/tmp`, so don't run two at once.
- `make lint` doesn't work with golangci-lint 2: `.golangci.yaml` is in the version 1 format.
- After changing `wire.go`, run `wire .` and commit `wire_gen.go`. Never edit it by hand.

## Rules a change must keep

- Exported names are public API. A breaking change also needs `cli`'s templates and `pkg` updated.
- The app owns `main.go` and calls `Run` or `Start`. Copper is a toolkit, not a framework.
- Dependencies come in through constructors and each package's `WireModule`; no global state.
- Each package reads its own config table through a `LoadConfig`, with defaults that work.
- Wrap errors with `cerrors.New(err, "failed to ...", tags)`. Log through `clogger.Logger`.
- Start background work with `Lifecycle.Go` and stop it on `Lifecycle.Shutdown()`.
- Transactions travel in the context; never expose `*sql.Tx`.
- A `http.ResponseWriter` wrapper must keep flushing and hijacking working.
- `go.mod` says Go 1.22. Raising it raises it for every app.
- Tests are external (`package x_test`) and call `t.Parallel()`.
