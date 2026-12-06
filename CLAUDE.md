# CLAUDE.md

This file guides AI agents working in this repository. The project is a terminal-only
fork of FlClash: the Go client in `tui/` drives the ClashMeta (mihomo) Core in-process and uses
a privileged Rust helper only for TUN. The Flutter, Android, and Windows tree has been
removed; do not add Flutter code or run Flutter commands.

## Where to look first

- [tui/README.md](tui/README.md): feature scope, keys, commands, data layout, daemon
  setup, TUN helper, and packaging.
- `tui/internal/catalog`: profile/custom-profile/script/rule stores in `store.json`
  (schema 6; schema-2 through schema-5 stores upgrade in place).
- `tui/internal/app`: App lifecycle, profile rendering, settings, scripts, providers,
  backup, route watcher, scheduler, and the daemon-facing backend.
- `tui/internal/dashboard`: optional Metacubexd download and the app-owned `<data-dir>/ui`
  directory served by the external controller at `/ui/`.
- `tui/internal/runtimecfg`: every runtime YAML is forced and sanitized here.
- `tui/internal/script`: JavaScript extension scripts evaluated with goja.
- `tui/internal/control`, `tui/internal/daemon`, `tui/internal/daemonclient`: control
  protocol, daemon process, and attached clients.
- `tui/internal/tui`: Bubble Tea model, views, and overlays.
- `tui/internal/helperclient`, `tui/internal/platform`: TUN helper and system proxy.
- `core/`: Go Core wrapper (`core/host.go`, `core/protocol.go`, `core/method.go`).
  `core/Clash.Meta` is a submodule; changes there are budgeted for features, not repairs.
- `services/helper`: Rust helper, built with `--features tui`.
- `assets/data`: GEOIP/GEOSITE/ASN databases copied by `make package-*` and installed
  under `/usr/lib/clash-cli/assets/data`.

## Commands

```bash
git submodule update --init core/Clash.Meta

cd tui
go build -o bin/clash-cli ./cmd/clash-cli
go test ./...
go test -race ./...
go vet ./...
gofmt -l .
```

Root forwarding targets:

```bash
make submodules
make build|core|helper|bundle|install|test|vet|fmt|static|package-linux|package-deb|clean
```

Release tags (`v*`) run `.github/workflows/release.yaml`: the tarball, static
binaries, amd64/arm64 `.deb` assets, and a signed apt repository plus homepage
on `gh-pages`.
The apt job requires the `APT_GPG_PRIVATE_KEY` secret and Pages enabled for
`gh-pages`; see `tui/README.md`.

Core and helper:

```bash
cd core && go test ./...
cargo test --manifest-path services/helper/Cargo.toml --locked --features tui
```

Static and cross-builds, used for platform or lifecycle changes:

```bash
cd tui
CGO_ENABLED=0 go build -o /tmp/clash-cli ./cmd/clash-cli
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -o /tmp/clash-cli-darwin ./cmd/clash-cli
```

## Architecture

- **Core boundary.** The Core host API is `core/host.go` (`InvokeMethod`,
  `SetEventListener`, `Shutdown`). Method names are `area.verb`, declared in
  `core/protocol.go`, dispatched by `core/method.go`, and called through
  `tui/internal/coreclient.Backend`. Arguments and results are structured JSON.
- **Lifecycle.** `app.App` owns start/stop/reload/close; the daemon owns the process in
  daemon mode. Keep intent latest-safe; do not add a competing shutdown owner.
- **Catalog.** `store.json` schema 6 is the source of truth for profiles, custom
  profiles, per-profile selections/overrides/extension/scripts, global rules, custom
  proxies, providers, and dialers. Schema-2 through schema-5 stores migrate in place.
  `profiles.json` remains for subscription metadata and backup compatibility.
- **Runtime pipeline.** Load the profile source, apply the selected JavaScript extension
  script, merge per-profile overrides, add/disable rules, then run
  `runtimecfg.Build`, which forces ports/mode/TUN, confines provider paths, and points
  `external-ui` at the app-owned dashboard directory (or an empty fallback). The
  result is passed to `config.setup` or patched live with `config.update` when safe.
- **Daemon.** `tui/internal/control` speaks protocol version 1 over a session-scoped Unix
  socket. It serves `app.*`, profile/rules/script/provider/settings operations, event
  subscriptions, and WebDAV/backup methods. `daemonclient` implements the attached CLI
  and TUI backends. The daemon owns subscription and WebDAV schedules when it runs.
- **TUN.** `tui/internal/helperclient` plus the `services/helper` `tui` feature launch
  `clash-cli-core` under a uid switch with only `CAP_NET_ADMIN`/`CAP_NET_RAW` and
  verify the embedded Core SHA-256.
- **Scripts.** `tui/internal/script` runs `main(config)` with goja and a short timeout;
  scripts return the transformed config object. The GUI/Rust evaluator is gone.
- **i18n.** All catalogs in `tui/internal/i18n` are keyed by the English UI text and
  must keep the same key set.
- **Data directory.** Default `~/.local/share/clash-cli`: `settings.json`,
  `profiles.json`, `store.json`, `profiles/`, `config.yaml`, `webdav.json`,
  `scheduler-state.json`, `core.log`, `providers/`, and the optional dashboard
  `ui/` (with `ui-off/` as its disabled fallback).

## Editing rules

- Run `gofmt`; comments must carry what the code cannot. The `comment-density` hook
  enforces the ratio.
- Do not edit `core/Clash.Meta` unless the feature genuinely belongs upstream; prefer
  solving mihomo quirks in the Go wrapper or TUI.
- Keep schema changes to one migration step per release and test upgrades from older
  stores.
- Conventional Commits are enforced by `tool/hooks/commit_msg.sh`. Do not add
  `Co-authored-by` trailers crediting a coding agent.
- Keep `tui/README.md`, `AGENTS.md`, and this file in sync when commands or invariants
  change.
- This fork no longer tracks the original FlClash remote; do not assume upstream merges.

## Known limitations

- MITM certificate tooling is not implemented in the Go Core.
- Importing the old Flutter app's `database.sqlite` needs a pure-Go SQLite driver, which
  is not packaged.
- macOS adaptation (TUN, helper packaging, host verification of system proxy) is
  deferred. Linux is the primary target.

## Before reporting done

Run `gofmt -l .`, `go build ./cmd/clash-cli`, `go vet ./...`, and `go test ./...` from
`tui/`. Run `go test -race` on packages whose concurrency changed. Run `go test ./...`
from `core/` for Core changes and the helper tests for `services/helper` changes. For
platform, lifecycle, daemon, or packaging changes, also run a `CGO_ENABLED=0` build and
the macOS cross-build. Name any check you could not run.
