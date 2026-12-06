# Clash CLI

A terminal client for the ClashMeta (mihomo) Go core, derived from FlClash. The Core runs
in-process; a privileged Rust helper is used only for TUN on Linux. Linux is the primary
target. macOS adaptation is deferred, and Windows and Android are out of scope. The
Flutter GUI tree has been removed; this repository is terminal-only.

## Features

- Nine pages: Dashboard, Proxies, Connections, Logs, Profiles, Settings, DNS, Rules, and
  IP quality.
- Profiles from local files, subscription URLs, share links, and structured custom
  profiles backed by `store.json` (schema 6).
- JavaScript extension scripts (goja), editable rules and per-profile extension,
  provider/rule-provider management, geo database updates, and proxy filter presets.
- Daemon mode with a control protocol, CLI attach, event-driven cache coherence,
  scheduled subscription/WebDAV updates, and a `systemd --user` service.
- TUN on Linux through the helper; system proxy on Linux and macOS.
- WebDAV backup/restore, profiles-only restore, update checks, traffic/memory detail,
  IP quality and service probes, and seven UI languages.
- Optional browser dashboard (Metacubexd) served by the external controller at `/ui/`.
- Scriptable commands for profiles, proxies, providers, rule providers, geo, settings,
  filters, scripts, WebDAV, helper, daemon, dashboard, backup, restore, update, and check.

## Build and run

```bash
git submodule update --init core/Clash.Meta
cd tui
make build
./bin/clash-cli --config ./profile.yaml --start
```

`make core`, `make helper`, `make bundle`, and `make install` package the privileged
core and TUN helper. `make package-linux` and `make package-deb` build release
archives; see [tui/README.md](tui/README.md) for keys, data layout, daemon setup, and
packaging details.

## Known limitations

- MITM certificate tooling is not implemented in the Go Core.
- Importing the old Flutter app's `database.sqlite` needs a pure-Go SQLite driver,
  which is not packaged; exported YAML profiles and subscription URLs still import.
- macOS TUN, helper packaging, and host verification are deferred.

## License

GPL-3.0. See [LICENSE](LICENSE).
