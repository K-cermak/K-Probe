# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

K-Probe is a self-hosted probe that checks devices in a local network (ping, HTTP) and exposes the latest results through a JSON API for tools such as Uptime Kuma. It deliberately does not send notifications. It targets Linux with systemd and ships as `.deb` / `.rpm` packages.

## Commands

`cli/` and `api/` are two independent Go modules (`KProbeCLI`, `KProbeAPI`) with no root module or `go.work`, so Go commands must run inside each of them:

```bash
cd cli && go build -o /tmp/kprobe . && go vet ./...
cd api && go build -o /tmp/kprobe-api . && go vet ./...
```

There are no automated tests and no linter config; CI (`.github/workflows`, push to `main` or `dev`) only builds the binaries and packages.

Running locally:

```bash
cd cli
go run . db init                      # creates ./db.sqlite (gitignored)
go run . keys set api_port 8080       # the default is 80
go run . config replace <file>
go run . scan all
go run . test scan <scan_name>        # verbose run, not saved to the history

cd ../api && go run .                 # reads ../cli/db.sqlite
```

- Without ldflags the database path is relative to the working directory: `db.sqlite` for the CLI, `../cli/db.sqlite` for the API. CI overrides `dbPath` in both modules to `/opt/kprobe/db.sqlite` and injects `cmd.Version` into the CLI.
- `db init` and `db reset` also chmod the directory containing the database to 0777.
- `db init`, `db reset` and `config replace` ask for confirmation on stdin; pipe the answer when scripting (`echo y | ...`).
- `/editor` serves the hardcoded path `/opt/kprobe/editor.html`, so it returns 404 in development. Open `web-editor/index.html` directly instead.

## Architecture

The CLI and the API never talk to each other; the SQLite database is their only interface.

- **CLI** (`cli/`) owns the schema and does all writes. Cron runs `kprobe scan ...`, which runs the selected scans in parallel and then stores the results in `history`. There is no scheduler or daemon for scanning.
- **API** (`api/`) is the long-running `kprobe.service` and only reads. `api_port`, `probe_name`, `editor_endpoint` and `api_show_reason` are read once at startup, so changing them requires `kprobe api restart`.
- **Web editor** (`web-editor/`) is a static page that only generates and loads config files. It has no backend.

Tables: `keys` (key-value settings, including `db_version`), `scans` (the loaded config, variables stored as JSON) and `history`.

### Scan flow

`cmd/scan.go:runScan` dispatches to `utils.PingAddress` or `utils.CheckHTTP`. Both return a `CheckResult` built with `Pass()` / `Fail(type, reason)`. The type constants in `utils/result.go` are exposed by the API as `error_type`, so existing values must not be renamed.

`utils/expression.go` holds the variable extraction and a recursive-descent expression parser. Besides the result, it tracks the "facts" that decided it, which become the failure reason.

`helpers.PrintError(true, ...)` exits the process with code 1; it is the standard way to abort in the CLI. The API's `PrintError` only logs.

## Things that must be kept in sync

- **Database schema**: a schema change needs the `CREATE TABLE` / default keys in `InitDatabase`, a new step appended to `migrations`, and a bump of `dbVersion` in both `cli/db/db.go` and `api/db/db.go`. Both programs refuse to work with a mismatched version, and users run `kprobe db migrate` by hand after an upgrade.
- **Config format**: parsing, quoting and validation are implemented twice, in `cli/cmd/config.go` and `web-editor/script.js`. The expression syntax also lives in `cli/utils/expression.go`.
- **New setting key**: `InitDatabase`, a migration for existing databases, and both `ViewKeys` and `SetKeys` in `cli/cmd/keys.go`.
- **New CLI command**: routing in `cli/main.go` (exact match on argument count via `ArgsMatch`), `cli/cmd/help.go` and the command list in `FAQ.md`.
- **Version bump**: `VERSION` is the source for packages and the CLI. The web editor footer has its own version and a list of compatible K-Probe versions.
- **Web editor scripts**: CI inlines the JS into a single `editor.html` by replacing exact `<script src="...">` strings. A new or reformatted script tag must match the list in the workflow, otherwise it is silently not inlined.

`FAQ.md` is the user documentation (installation, commands, API fields, upgrade steps); `README.md` is only the overview.

## Naming

The product is called **K-Probe** in all texts. The command, package, service and install directory stay `kprobe`.
