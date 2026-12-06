# AGENTS.md

This repository is Clash CLI, a terminal-only fork of FlClash. Read [CLAUDE.md](CLAUDE.md) and
[tui/README.md](tui/README.md) before changing code.

- Active product: `tui/` (Go TUI, Linux primary; macOS deferred).
- Shared Go Core: `core/` and the `core/Clash.Meta` submodule.
- Privileged TUN helper: `services/helper/` (Rust, built with `--features tui`).
- Geo assets: `assets/data/`.
- Optional web dashboard: `tui/internal/dashboard`; `clash-cli dashboard install`
  populates `<data-dir>/ui`, which the external controller serves at `/ui/`.
- The Flutter, Android, and Windows tree has been removed. Do not add Flutter code or
  run Flutter commands.

Build and test:

```bash
git submodule update --init core/Clash.Meta
cd tui
go build ./cmd/clash-cli
go vet ./...
go test ./...
cd ../core && go test ./...
cargo test --manifest-path ../services/helper/Cargo.toml --locked --features tui
```

Release tags publish the tarball, static binaries, `.deb` assets, and a signed
apt repository plus homepage on `gh-pages`; the workflow needs the
`APT_GPG_PRIVATE_KEY` secret and Pages enabled (see `tui/README.md`).

The original FlClash `upstream` remote has been removed; this fork is maintained as a
terminal-only client.
