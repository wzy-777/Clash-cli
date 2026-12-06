# Clash CLI

Clash CLI drives the Go Core in-process by default and uses a privileged helper
for TUN. Linux is the primary target; macOS adaptation
is deferred (see [macOS support](#macos-support-deferred)). Windows and Android
are out of scope. This repository is terminal-only; the Flutter GUI tree has
been removed.

## Status

Implemented:

- Profile import from a local YAML file or an HTTP subscription URL.
- Active profile selection, import, update, delete, and reload.
- Subscription metadata from the `Subscription-Userinfo` response header,
  shown as used/total traffic and expiry.
- GeoIP/GeoSite databases seeded from the packaged assets on first Core init,
  so GEOIP/GEOSITE rules do not need a GitHub download to start.
- Bulk and scheduled subscription updates for every URL profile, with
  per-profile enable flags and intervals.
- Structured custom profiles backed by a versioned `store.json`: proxies,
  proxy groups, rules, rule providers, dialers, and DNS/NTP/sniffer/TUN
  overrides, editable through `$VISUAL`/`$EDITOR`. Custom groups may name a
  subscription profile in `use`; it is injected as a file-backed proxy
  provider.
- External provider management: list, update, preview, and side-load runtime
  proxy and rule-set providers, plus a Rule providers page for URL/file
  import, label/URL edits, reorder, sync, preview, and reference-safe removal.
- JavaScript extension scripts stored in the catalog: create, edit, fetch from
  a URL, select per profile, and preview their effect. Scripts run with a
  `main(config)` entry point before overrides, added rules, and the runtime
  sanitizer.
- Geo database updates on demand (`geo update`), geo auto-update and interval
  settings, and per-database URL overrides.
- Share-link import from vmess/vless/ss/trojan links, share-link display for a
  selected proxy, and the same operations as scriptable commands.
- Core start/stop, proxy groups, node selection and pinning, single-node or
  group delay tests (honoring per-group `test-url`), search, delay/name sorting,
  a hide-timeout filter, jump-to-selected, and add-to-local for plain and
  provider-backed nodes.
- Live and recent connections with search, network/rule/app/proxy filters,
  grouping by app/host/rule/exit, sorting, process/port/speed/duration columns,
  a detail overlay with GeoIP/ASN and special proxy/rule fields, OSC52 copy,
  and connection close.
- Logs with search, exact level toggles, parsed route lines, export, level
  filter, and follow/scroll with a doubled paused buffer.
- DNS queries with answers, search and type/initiator/cache/rcode filters, a
  detail overlay, cached/failed status, follow/scroll, and clear.
- Rules page: type, payload, and target columns parsed from the generated
  runtime config, plus an editor for app-wide added rules with search,
  presets, and reordering.
- Reusable proxy filter presets (label plus regex) stored in `settings.json`,
  managed with `filters list/add/edit/delete/move`, validated through the
  Core's `filter.validate`, and available from a TUI manager opened with `F`
  on the Proxies page or the Settings row.
- IP quality page: outbound IP and country through the selected proxy,
  classification (type, level, organization, ASN, flags) with a three-day cache
  and five-minute failure cooldown, plus per-service streaming/AI unlock status,
  node/IP route resolution, chains, and hits. Service order and enablement are
  saved in settings and managed in the TUI.
- A Dashboard OUTBOUND row, traffic history with peak and an ASCII sparkline,
  and a memory detail view with a release action that reports freed bytes.
- English, Chinese, Japanese, Russian, French, Spanish, and Korean UI.
  `language=auto` follows `LC_ALL`/`LC_MESSAGES`/`LANG`; `en`, `zh`, `ja`,
  `ru`, `fr`, `es`, and `ko` force a language, and regional forms such as
  `ja_JP` are accepted.
- Traffic, total traffic, and memory.
- Settings page: mixed port, mode, log level, LAN, IPv6, TUN and TUN stack,
  system proxy, the external controller and secret, an optional web dashboard,
  test URL, delay timeout, certificate verification, subscription auto-update,
  the daemon user service, scheduled WebDAV backup, and geo update settings.
- Optional web dashboard: `dashboard install` downloads Metacubexd into
  `<data-dir>/ui`, and the Core serves it from the external controller at
  `/ui/`. Profiles cannot point the controller at their own UI files.
- TUN through the `clash-cli` helper: the Core runs as the installing user
  with only `CAP_NET_ADMIN` and `CAP_NET_RAW`, and the app talks to it over a
  session-scoped Unix socket.
- Persistent proxy selections across restarts.
- Scriptable commands: `profiles`, `proxy`, `providers`, `rule-providers`,
  `geo`, `settings`, `filters`, `webdav`, `helper`, `daemon`, `backup`,
  `restore`, and `check`.
- WebDAV backup/restore with Basic or Digest authentication, plus scheduled
  uploads owned by the daemon or a standalone TUI.
- Profiles-only restore that merges the catalog, with `compatible` and
  `override` strategies, over both a local archive and the daemon control
  protocol.
- Update checks against the GitHub releases API, with a release-page redirect
  fallback, semantic version comparison, SHA-256 verification, and
  package-manager instructions; `update download` fetches the matching asset.
- Connectivity and route tracking: a netlink watcher on Linux (interface
  polling on other platforms) reports `network.changed`, the TUI watches
  `route.watch`, refreshes proxies on `routeChanged`, and verifies probe
  answers with `route.check`.
- Background refresh for remote rule providers, persisted in
  `scheduler-state.json` and owned by whichever process runs the scheduler.
- A first-run disclaimer accepted interactively, by `-accept-disclaimer`, or
  by `CLASH_CLI_ACCEPT_DISCLAIMER=1`, with the accepted version stored in
  `settings.json`.
- `daemon install-service`, `uninstall-service`, and `service-status` manage a
  `systemd --user` unit without root, and `settings set auto-start on|off`
  wraps the same actions.
- System proxy on Linux (GNOME/MATE `gsettings` or KDE `kwriteconfig`) and
  macOS (`networksetup`).

Not yet ported:

- MITM certificate tooling (the current core returns not implemented).
- GUI data migration: importing the Flutter app's `database.sqlite` (subscriptions,
  custom profiles, scripts, and provider definitions) needs a pure-Go SQLite
  driver, which is not packaged. `profiles import` still accepts exported YAML
  files and subscription URLs.

Windows and Android are not targets for the terminal client. The legacy
Flutter/Android application remains in the repository as reference only.

## macOS support (deferred)

macOS adaptation is deferred until after Linux parity. The non-TUN paths build
and run on macOS, but they are not verified on a host:

- TUN: the helper's TUI profile is Linux-only; the app fails closed on macOS.
- System proxy: implemented with `networksetup`, but only cross-built so far.
- Connectivity: interface polling until a native reachability watcher lands.
- Helper install/service and packaging: no launchd equivalent yet;
  `daemon install-service` reports that systemd is Linux-only.

Linux remains the primary target until this pass is scheduled.

## Build

The ClashMeta submodule is required:

```bash
git submodule update --init --recursive
cd tui
make build
```

`make build` writes `bin/clash-cli`. The module uses `core` through a local
`replace`, so run Go commands from `tui/`:

```bash
make test
make vet
make fmt
```

### Privileged core and helper

TUN needs two extra binaries beside the TUI:

```bash
make core      # bin/clash-cli-core
make helper    # bin/clash-cli-helper, with the core SHA-256 embedded
make bundle    # dist/bundle/ with all three binaries
```

`make helper` builds the Rust helper with `--features tui` and passes
`CORE_SHA256` from `bin/clash-cli-core`. The helper refuses to launch a core
whose digest differs, that is writable by group or others, or that carries
file capabilities. The Core is executed with the installing user's uid/gid and
only `CAP_NET_ADMIN|CAP_NET_RAW`.

Install under the paths the client expects:

```bash
sudo make install                 # PREFIX=/usr by default
sudo /usr/lib/clash-cli/clash-cli-helper install
clash-cli helper status
```

The helper's `install` command writes and starts
`/etc/systemd/system/clash-cli-helper.service`; it must run through
`pkexec`/`sudo` because the service runs as root and drops to the invoking
user for the Core. `clash-cli helper install` refuses a helper or parent
directory that is not root-owned and free of group/other write bits, so a
downloaded bundle cannot be elevated into root. `make install` installs:

```text
/usr/bin/clash-cli
/usr/lib/clash-cli/clash-cli-core
/usr/lib/clash-cli/clash-cli-helper
/usr/lib/clash-cli/assets/data/{GEOIP.metadb,GEOIP.dat,GEOSITE.dat,ASN.mmdb}
```

The geo databases are copied into the data directory on the first Core init
when they are missing, so GEOIP/GEOSITE rules do not need a GitHub download on
first start. A static binary without a bundle falls back to the Core's own
download; `CLASH_CLI_GEO_DIR` points the client at another asset directory.

`clash-cli helper install|uninstall` elevates the helper itself with
`pkexec` when available, otherwise `sudo`. `CLASH_CLI_HELPER` overrides the
helper path for development, `CLASH_CLI_CORE` overrides the core path, and
`CLASH_CLI_HELPER_SOCKET` overrides
`/run/clash-cli/helper.sock`. Without `CLASH_CLI_CORE`, the client looks
for the core in `/usr/lib/clash-cli`, `/usr/local/lib/clash-cli`, and
beside the TUI binary, so both `PREFIX=/usr` and `PREFIX=/usr/local` work.

### Static binaries

`make static` cross-compiles CGO-free TUI binaries for Linux (amd64, arm64)
and macOS (amd64, arm64) into `dist/`:

```bash
make static
# only some targets, or a different output directory:
OUT_DIR=out ./scripts/build-static.sh linux/amd64 linux/arm64
# limit the Make matrix:
make static STATIC_TARGETS=linux/arm64
```

Artifacts are named `clash-cli-<os>-<arch>`. All four targets compile the Go
Core with `CGO_ENABLED=0`. `make clean` removes `bin/` and `dist/`.

### Release packaging

`make package-linux` builds the TUI, privileged core, and helper, verifies that
the helper embeds the current core digest, and writes
`dist/clash-cli-<version>-linux-amd64.tar.gz` plus a `.sha256` file. The
archive contains `clash-cli`, `clash-cli-core`, `clash-cli-helper`,
`assets/`, `README.md`, and `LICENSE`. Override the version with `VERSION=`,
which is also injected into `clash-cli version`.

`make package-deb` builds a native Debian package for the host architecture
(`dist/clash-cli_<version>_<arch>.deb`) with the same binaries, the geo
assets, and the `clash-cli.service` user unit:

```bash
make package-deb
sudo apt install ./dist/clash-cli_0.1.0_arm64.deb
systemctl --user daemon-reload
systemctl --user enable --now clash-cli.service
```

The service runs `clash-cli daemon run -start`, so the Core and mixed port
come back after a reboot (with `loginctl enable-linger "$USER"`) without
opening the TUI. `clash-cli --attach` connects the interface to it.

Pushing a `v*` tag runs `.github/workflows/release.yaml`: it builds the Linux
bundle (with the helper), static TUI binaries for Linux arm64 and macOS
amd64/arm64, and `.deb` packages for amd64 and arm64 (the arm64 package uses
the `ubuntu-24.04-arm` runner). It creates or updates the GitHub release with
the bundle, the static binaries, and the `.deb` files, then rebuilds the
signed apt repository published from the `gh-pages` branch.

### Install from the apt repository

The `gh-pages` branch is a signed Debian repository, and `tool/install.sh` is
served from its root, so one command installs the package; later releases
arrive through `apt upgrade`:

```bash
curl -fsSL https://wzy-777.github.io/Clash-cli/install.sh | sudo sh
```

To configure apt manually instead:

```bash
sudo install -d -m 0755 /etc/apt/keyrings
curl -fsSL https://wzy-777.github.io/Clash-cli/clash-cli.gpg |
  sudo tee /etc/apt/keyrings/clash-cli.gpg >/dev/null
echo "deb [signed-by=/etc/apt/keyrings/clash-cli.gpg] https://wzy-777.github.io/Clash-cli/ stable main" |
  sudo tee /etc/apt/sources.list.d/clash-cli.list
sudo apt update
sudo apt install clash-cli
```

`tool/apt-repo.sh` rebuilds `Packages`, `Release`, and the signatures, copies
`tool/install.sh` and the homepage source `tool/site/index.html` to the site
root, and keeps the newest three versions per architecture. Each release also
attaches the same `.deb` files for offline installation.

One-time repository setup:

1. Create a dedicated signing key and store it as the `APT_GPG_PRIVATE_KEY`
   secret; the workflow derives the public keyring from it:

   ```bash
   export GNUPGHOME=$(mktemp -d)
   gpg --batch --passphrase '' --quick-gen-key 'Clash CLI apt repository' ed25519 sign never
   gpg --armor --export-secret-keys > clash-cli-apt-signing-key.asc
   gh secret set APT_GPG_PRIVATE_KEY < clash-cli-apt-signing-key.asc
   gpg --armor --export > clash-cli-apt-key.asc  # keep a backup
   ```

2. Run a `v*` release so the workflow creates `gh-pages`, then enable Pages
   for that branch (Settings → Pages → Deploy from a branch → `gh-pages` /
   `/`), or run:

   ```bash
   gh api -X POST repos/wzy-777/Clash-cli/pages \
     -f 'source[branch]=gh-pages' -f 'source[path]=/'
   ```

### CI

`.github/workflows/tui.yaml` runs on pushes and pull requests touching
`tui/**`, `services/helper/**`, `core/host.go`, `core/server.go`, or the
workflow itself. It checks Go formatting, runs `go test ./...` and
`go vet ./...`, builds the TUI, tests the Rust helper with and without
`--features tui`, builds a release helper against a freshly built core, and
uploads the static matrix binaries as workflow artifacts. The same Go checks
run locally with:

```bash
cd tui
test -z "$(gofmt -l .)"
go test ./...
go vet ./...
CGO_ENABLED=0 go build -o /tmp/clash-cli ./cmd/clash-cli
```

## Run

```bash
./bin/clash-cli
./bin/clash-cli --config ./profile.yaml
./bin/clash-cli --url 'https://example.com/subscription'
./bin/clash-cli --start
./bin/clash-cli --attach
./bin/clash-cli --attach --daemon-socket /run/user/$(id -u)/clash-cli/daemon.sock
./bin/clash-cli --check --config ./profile.yaml
./bin/clash-cli --attach profiles list
./bin/clash-cli --daemon-socket /run/user/$(id -u)/clash-cli/daemon.sock settings show
```

Scriptable data commands (`profiles`, `proxy`, `settings`, `filters`, `backup`,
and `webdav`) use a running daemon automatically when its socket serves the same
data directory, or when `--attach`/`--daemon-socket` precedes the command.
`helper`, `check`, and `restore` stay local so they can inspect the helper or
replace the data directory without a live daemon.

Scriptable commands share the same data directory and settings:

```bash
./bin/clash-cli profiles list
./bin/clash-cli profiles import ./profile.yaml
./bin/clash-cli profiles import 'https://example.com/subscription'
./bin/clash-cli profiles import label=Work age-key=AGE-SECRET-KEY-... 'https://example.com/work'
./bin/clash-cli profiles import-link 'vmess://...' -label relay
./bin/clash-cli profiles add-link Work 'ss://...'
./bin/clash-cli profiles create Work
./bin/clash-cli profiles show Work
./bin/clash-cli profiles edit Work
./bin/clash-cli profiles move Work 1
./bin/clash-cli profiles rename Work Office
./bin/clash-cli profiles set-url Office 'https://example.com/office'
./bin/clash-cli profiles set-age-key Office AGE-SECRET-KEY-...
./bin/clash-cli profiles set-auto-update Office on 12
./bin/clash-cli profiles rename-proxy my-proxy my-node
./bin/clash-cli profiles rename-group Office Proxy Main
./bin/clash-cli profiles rename-rule-provider ads ads2
./bin/clash-cli profiles rename-proxy-provider pool pool2
./bin/clash-cli profiles override show Work
./bin/clash-cli profiles override set Work dns enable true
./bin/clash-cli profiles override unset Work dns enable
./bin/clash-cli profiles provider-option show Work
./bin/clash-cli profiles provider-option set Work airport filter HK
./bin/clash-cli profiles provider-option set Work airport health-check.interval 600
./bin/clash-cli profiles provider-option unset Work airport filter
./bin/clash-cli profiles import-custom ./config.yaml Imported
./bin/clash-cli profiles preview Work
./bin/clash-cli profiles extend show Work
./bin/clash-cli profiles dialer set Work local Auto
./bin/clash-cli profiles use Work
./bin/clash-cli profiles update Work
./bin/clash-cli profiles update-all
./bin/clash-cli profiles delete Work -yes
./bin/clash-cli proxy list
./bin/clash-cli proxy list Smoke
./bin/clash-cli proxy select Smoke DIRECT
./bin/clash-cli proxy ip
./bin/clash-cli proxy ip DIRECT
./bin/clash-cli proxy services
./bin/clash-cli proxy services DIRECT
./bin/clash-cli proxy links
./bin/clash-cli proxy links Smoke
./bin/clash-cli providers list
./bin/clash-cli providers update airport
./bin/clash-cli providers sideload airport ./airport.yaml
./bin/clash-cli providers preview ads
./bin/clash-cli rule-providers list
./bin/clash-cli rule-providers add ads 'https://example.com/ads.yaml' -behavior domain -format yaml
./bin/clash-cli rule-providers import local ./local.yaml
./bin/clash-cli rule-providers edit ads -label advertising -url 'https://example.com/ads2.yaml'
./bin/clash-cli rule-providers move ads up
./bin/clash-cli rule-providers sync ads
./bin/clash-cli rule-providers preview ads
./bin/clash-cli rule-providers remove ads -yes
./bin/clash-cli geo update
./bin/clash-cli geo update GEOIP
./bin/clash-cli rules list
./bin/clash-cli rules added
./bin/clash-cli rules add 'DOMAIN-SUFFIX,ads.example,REJECT'
./bin/clash-cli rules edit 1 'DOMAIN-SUFFIX,ads.example,DIRECT'
./bin/clash-cli rules move 1 down
./bin/clash-cli rules delete 1 -yes
./bin/clash-cli settings show
./bin/clash-cli settings set mode global
./bin/clash-cli settings set http-port 8080
./bin/clash-cli settings set authentication true
./bin/clash-cli settings set external-controller true
./bin/clash-cli settings set external-ui true
./bin/clash-cli dashboard install
./bin/clash-cli dashboard install -listen 0.0.0.0:9090
./bin/clash-cli dashboard status
./bin/clash-cli settings set append-system-dns true
./bin/clash-cli settings edit hosts
./bin/clash-cli settings edit app-dns
./bin/clash-cli filters list
./bin/clash-cli filters add 'Hong Kong' '(?i)hk|hong\s*kong'
./bin/clash-cli filters edit 'Hong Kong' -regex '(?i)hk'
./bin/clash-cli filters move 'Hong Kong' up
./bin/clash-cli filters delete 'Hong Kong' -yes
./bin/clash-cli settings set system-proxy true
./bin/clash-cli settings set tun false
./bin/clash-cli settings set webdav-backup true
./bin/clash-cli settings set webdav-interval 12
./bin/clash-cli webdav show
./bin/clash-cli webdav set -url https://dav.example.com/dav -user alice -password secret
./bin/clash-cli webdav test
./bin/clash-cli helper status
./bin/clash-cli helper logs
./bin/clash-cli helper install
./bin/clash-cli daemon run
./bin/clash-cli daemon status
./bin/clash-cli daemon stop
./bin/clash-cli daemon install-service
./bin/clash-cli daemon service-status
./bin/clash-cli daemon uninstall-service
./bin/clash-cli backup ~/clash-cli-backup.zip
./bin/clash-cli restore ~/clash-cli-backup.zip -yes
./bin/clash-cli restore ~/clash-cli-backup.zip -profiles-only -strategy compatible -yes
./bin/clash-cli backup --webdav
./bin/clash-cli backup --webdav -remote nightly.zip ./nightly-backup.zip
./bin/clash-cli restore --webdav -yes
./bin/clash-cli restore --webdav -remote nightly.zip -yes
./bin/clash-cli update check
./bin/clash-cli update download
./bin/clash-cli check -config ./profile.yaml
```

`settings set` accepts `mixed-port`, `http-port`, `socks-port`, `redir-port`,
`tproxy-port`, `authentication`, `auth-username`, `auth-password`,
`external-controller`, `external-controller-address`,
`external-controller-secret`, `external-ui`, `mode`, `log-level`,
`allow-lan`, `ipv6`, `tun`,
`tun-stack`, `find-process-mode` (`always`, `strict`, `off`),
`close-connections-on-change`, `only-statistics-proxy`, `interface-name-mode`,
`interface-name`, `bypass-private-route`, `disable-keep-alive`,
`keep-alive-idle`, `keep-alive-interval`, `routing-mark`, `bypass-domain`,
`system-proxy`, `test-url`, `delay-timeout`, `skip-cert-verify`,
`unified-delay`, `tcp-concurrent`, `geodata-loader`, `hosts`,
`append-system-dns`, `app-dns`, `app-tun`, `user-agents`, `user-agent`,
`check-certificate`, `auto-update`, `update-interval`, `webdav-backup`,
`webdav-interval`, `auto-start`, `geo-auto-update`, `geo-update-interval`,
`geoip-url`, `geosite-url`, `mmdb-url`, `asn-url`, `filters`, and
`language`.
`settings edit hosts`, `app-dns`, `app-tun`, `user-agents`, `bypass-domain`, or
`filters` opens `$VISUAL`/`$EDITOR` on the YAML document. Inbound ports are unique and
range from 1024 to 49151; `0` disables the optional HTTP, SOCKS, redir, and
tproxy listeners. Enabling authentication or the external controller generates
missing credentials. The controller listens on `127.0.0.1:9090` by default and
never writes skip-auth prefixes. `external-ui` requires the external controller
and makes it serve `<data-dir>/ui` at `/ui/`; `dashboard install` populates that
directory. Toggling `external-ui` reloads the runtime config. Hosts, DNS/TUN
app-wide overrides, TUN
interface and keep-alive fields, the geodata loader, and the User-Agent list
reload the runtime config; mode, log level, LAN, IPv6, ports, delay options,
authentication, connection settings, and the geo update URLs and interval patch
the running Core through `config.update`. Changing `tun` while the Core runs
restarts it on the other backend. `auto-start` installs or removes the user
service. `system-proxy` is applied only while a Core runs and is cleared when it
stops. The `hosts`, `app-dns`, and `app-tun` values are YAML documents; app DNS
accepts only the normal-profile keys (`nameserver`, `fallback`,
`enhanced-mode`, and the other keys a subscription may safely override).
App-wide DNS reaches file and URL profiles; app-wide TUN applies to every
profile beneath its own TUN values. `proxy list` and `proxy select` apply the
active profile without starting listeners, so they do not touch the system
proxy; a selection is stored in `settings.json` and applied the next time the
Core starts. A `-data-dir` flag may be placed before or after the subcommand.

## Web dashboard

The Core can host an optional browser dashboard under `/ui/`; it never serves a
dashboard from profile files. Install and enable it in one step:

```bash
./bin/clash-cli dashboard install
```

This downloads Metacubexd's static build into `<data-dir>/ui`, points its
default backend at the page origin, turns on the external controller if needed,
and sets `external-ui`. The command prints the controller secret and the
dashboard URL. Use `-listen host:port` to bind the
controller for LAN access, for example:

```bash
./bin/clash-cli dashboard install -listen 0.0.0.0:9090
```

Then open `http://<controller-address>/ui/` and enter the controller address and
secret. `dashboard status` reports whether a dashboard is installed and prints
the URL. `-url` overrides the archive source; the default is Metacubexd's
gh-pages build, and the archive is not checksum-verified. The `external-ui`
setting controls serving without reinstalling; `settings set external-ui false`
switches `/ui/` back to a disabled fallback page.

## Custom profiles

Custom profiles are structured documents stored in `<data-dir>/store.json`
(schema 5). Imported file and URL profiles are migrated into the same store on
first use; schema 2, 3, and 4 stores are upgraded in place, and `profiles.json`
remains for subscription metadata/backward compatibility.

```bash
./bin/clash-cli profiles create Work
./bin/clash-cli profiles edit Work
./bin/clash-cli profiles use Work
./bin/clash-cli profiles show Work
./bin/clash-cli profiles preview Work
./bin/clash-cli profiles import-custom ./config.yaml Imported
```

`profiles preview` prints the generated runtime YAML and its warnings without
writing `config.yaml` or activating the profile. In the TUI, `P` on the
Profiles page opens the same view.

`profiles import-custom` reads a full mihomo config and turns it into a
structured custom profile: proxies, groups, rules, rule providers, proxy
providers, dialers, and DNS/NTP/sniffer/TUN overrides. `SUB-RULE` rules and
providers the catalog cannot represent are dropped with a warning. Passing a
label that already exists requires `-yes`; `-no-edit` skips the editor that
otherwise opens after the import.

`profiles edit` opens this YAML shape in `$VISUAL`, `$EDITOR`, or `vi`:

```yaml
proxies:
  - name: local
    type: direct
proxy-providers:
  - label: airport
    type: http
    url: https://example.com/sub
    interval: 3600
    health-check:
      enable: true
      url: https://www.gstatic.com/generate_204
      interval: 600
proxy-groups:
  - name: Auto
    type: url-test
    use: [airport]
  - name: Proxy
    type: select
    proxies: [local]
rule-providers:
  - label: Ads
    url: https://example.com/ads.yaml
    behavior: domain
    format: yaml
rules:
  - RULE-SET,Ads,REJECT
  - MATCH,Auto
dialers:
  local: Auto
dns:
  enable: true
  enhanced-mode: fake-ip
tun:
  mtu: 9000
```

The document is validated with `catalog.Validate` before it is written, so
duplicate names, unknown rule actions, `RULE-SET` rules naming an undeclared
provider, group `use` naming an undeclared proxy provider, file proxy
providers, and rule targets that are not a group, named proxy, or
`DIRECT`/`REJECT`-style target are rejected. Removing a proxy from a group
keeps the proxy if another profile still references it; unreferenced custom
proxies are removed. A rule provider that is still named by a `RULE-SET` rule
and a proxy provider that is still named by a group `use` cannot be removed.
Proxy definitions, proxy providers, and rule providers are app-wide, so
editing one in a custom profile updates it for every profile that references
the same name. A definition-level `dialer-proxy` is still accepted; a catalog
dialer overrides it. Both forms take part in the loop check, so a chain that
leads back to its own proxy is rejected.

The `dialers` section maps a proxy name to the group or proxy that carries it.
It is managed either in the document or with:

```bash
./bin/clash-cli profiles dialer show Work
./bin/clash-cli profiles dialer set Work local Auto
./bin/clash-cli profiles dialer unset Work local
```

Before a custom document is written, every proxy definition is checked with
`core.proxy.validate`; per-proxy parser errors are reported before anything is
saved.

Per-profile proxy-provider options in `store.json` (health check, filter,
exclude filter, and override fields) are merged into the matching provider;
unknown option labels produce a warning. Provider cache paths are rewritten
beneath `<data-dir>/providers/proxies/`.

`dns`, `ntp`, `sniffer`, and `tun` sections become per-profile overrides; only
the keys present in the document are written, and the forced TUN keys
(`enable`, `device`, `stack`, route and DNS-hijack fields) are owned by the
runtime builder. Omitting a section keeps the previous override; writing
`dns: {}` clears it.

File and URL profiles use the same override store, managed with:

```bash
./bin/clash-cli profiles override show Work
./bin/clash-cli profiles override set Work dns enable true
./bin/clash-cli profiles override set Work sniffer sniff '{"http":{"ports":[80]}}'
./bin/clash-cli profiles override unset Work dns enable
```

Values are parsed as YAML, so scalars, lists, and mappings work. Overrides are
deep-merged over the profile before forced fields and host-changing
neutralization are applied; `dns.listen` and `ntp.write-to-system` are still
cleared. On the DNS page, `e` opens the active profile's DNS override mapping
in `$VISUAL`/`$EDITOR`; saving replaces the whole DNS override section, so
deleting a line removes that override.

Per-provider options for either a custom provider or a provider already in a
file/URL profile are managed with:

```bash
./bin/clash-cli profiles provider-option show Work
./bin/clash-cli profiles provider-option set Work airport filter HK
./bin/clash-cli profiles provider-option set Work airport health-check.interval 600
./bin/clash-cli profiles provider-option set Work airport override.udp true
./bin/clash-cli profiles provider-option unset Work airport filter
```

Fields are `filter`, `exclude-filter`, `health-check.url`,
`health-check.interval`, `health-check.timeout`, `health-check.lazy`,
`health-check.expected-status`, `override.additional-prefix`,
`override.additional-suffix`, `override.udp`, `override.skip-cert-verify`, and
`override.ip-version`. Options that name a provider absent from the rendered
`proxy-providers` block produce a warning and are ignored.

## Added rules and profile extension

App-wide added rules are prepended to every file and URL profile whose
extension type is `standard`, which is the default. A rule with target `MATCH`
is a placeholder: it uses the profile's `match-target` when set, otherwise the
target of the profile's last `MATCH` rule. Individual added rules can be
disabled per profile.

```bash
./bin/clash-cli rules added
./bin/clash-cli rules add 'DOMAIN-SUFFIX,ads.example,REJECT'
./bin/clash-cli rules edit 1 'DOMAIN-SUFFIX,ads.example,DIRECT'
./bin/clash-cli rules move 1 up
./bin/clash-cli rules delete 1 -yes
./bin/clash-cli profiles extend show Work
./bin/clash-cli profiles extend match Work Auto
./bin/clash-cli profiles extend disable Work 1
./bin/clash-cli profiles extend enable Work 1
./bin/clash-cli profiles extend type Work standard
```

`profiles extend type` also accepts `script`, which selects the script
extension pipeline. Added rules are still prepended after the script runs, so a
script profile is not isolated from app-wide rules. On the Rules page, `v`
switches between the generated runtime rules and the added-rule editor; the
editor adds, edits, deletes, reorders, searches, and applies the same presets as
the GUI.

## Extension scripts

Scripts are stored in `store.json` and evaluated with goja before overrides and
added rules are applied. The entry point receives the profile config and must
return a configuration object; returning nothing keeps the profile unchanged.

```javascript
const main = (config) => {
  return config;
}
```

A bare function expression and scripts that define `main` through a
declaration, `const`, or `globalThis` are all accepted. `console.log` and the
other console methods write to `core.log`. Evaluation is limited to two
seconds, a missing selected script is an error, and an empty script falls back
to the standard pipeline with a warning.

```bash
./bin/clash-cli scripts list
./bin/clash-cli scripts add marker -file marker.js
./bin/clash-cli scripts add remote -url https://example.com/script.js
./bin/clash-cli scripts show marker
./bin/clash-cli scripts edit marker
./bin/clash-cli scripts update remote
./bin/clash-cli scripts delete marker -yes
./bin/clash-cli profiles script show Work
./bin/clash-cli profiles script set Work marker
./bin/clash-cli profiles script clear Work
./bin/clash-cli profiles preview Work
```

On the Profiles page, `x` opens the Scripts overlay: `a` creates a script,
`e` edits it with `$VISUAL`/`$EDITOR`, `u` fetches it from its URL, `d`
deletes it after confirmation, `enter` selects it for the highlighted profile,
and `c` clears the selection. The selected script and extension type are shown
under the profile list, and runtime previews list script warnings or errors.

## Filter presets

Proxy filter presets are a label plus a regex stored in `settings.json`:

```yaml
filters:
  - label: Hong Kong
    regex: '(?i)hk|hong\s*kong'
```

The list is seeded with the GUI defaults on first run. Every regex is validated
with the Core's `filter.validate` before it is written; an invalid regex leaves
the previous list untouched and reports the label and the parser message.
`settings set filters <yaml>` and `settings edit filters` replace the whole
list. The commands are:

```bash
./bin/clash-cli filters list
./bin/clash-cli filters add 'Hong Kong' '(?i)hk'
./bin/clash-cli filters edit 'Hong Kong' -label HK -regex '(?i)hk'
./bin/clash-cli filters delete 'Hong Kong' -yes
./bin/clash-cli filters move 'Hong Kong' up
```

A label may be given instead of a 1-based position. Changes go through the
daemon when one serves the data directory, so the running TUI receives them as
`app.settingsChanged`. On the Proxies page `F` opens the same manager, and the
Settings row shows the current count. In the manager `a`/`e`/`d` add, edit,
and delete, `J`/`K` reorder, `i` applies the selected regex to the Proxies
filter with the same engine the Core validates it with, and `c` copies it with
OSC52 for a group filter or provider option edited elsewhere. Typing in the
proxy search box switches back to a literal search.

## Language

`settings set language auto|en|zh|ja|ru|fr|es|ko` (or the Settings row)
controls the TUI language. Explicit values also accept regional forms such as
`ja_JP` or `zh-CN`. `auto` reads `LC_ALL`, then `LC_MESSAGES`, then `LANG`, and
falls back to English. Page titles, section labels, settings, help, empty
states, and footer hints are translated; CLI output and log payloads stay as
emitted by the core.

On activation the base document is rendered by `internal/customprofile`, then
passed through `internal/runtimecfg`, which forces the mixed port, mode, log
level, TUN state, disables profile-owned listeners/controllers/iptables/NTP
writes, and confines provider paths beneath `<data-dir>/providers/`. Removed
listeners, cleared DNS listeners, unknown provider options, and dropped
dialers are reported as warnings in `core.log` and counted in the footer
notice.

In the TUI, `c` creates a custom profile and `e` opens its editor; `enter`
activates it and `d` deletes it.

## TUN

TUN requires the helper service. The TUI does not need elevated capabilities;
it opens a 0600 Unix socket under `/run/user/<uid>/clash-cli/`, asks the
helper to launch `clash-cli-core` against that socket, and verifies the
connecting core's uid and pid. The helper starts the core as the installing
user with only `CAP_NET_ADMIN|CAP_NET_RAW` and verifies the embedded SHA-256
before every launch.

```bash
sudo make install
sudo /usr/lib/clash-cli/clash-cli-helper install
clash-cli helper status    # protocol, helper path, core path and digest
clash-cli settings set tun true
clash-cli                # press s
```

`helper logs` returns the helper's bounded in-memory log. TUN is only wired on
Linux; macOS system proxy works, but enabling TUN there fails closed with an
explanation.

## Daemon

The daemon serves the control protocol on a Unix socket and owns the Core, so
the proxy keeps running after the TUI exits:

```bash
./bin/clash-cli daemon run -start   # start the active profile with the daemon
./bin/clash-cli daemon status
./bin/clash-cli daemon stop
./bin/clash-cli --attach            # drive the running Core from the TUI
# isolate it:
./bin/clash-cli daemon run -socket /run/user/$(id -u)/clash-cli-test.sock
```

`-start` starts the active profile before the socket is served; without it the
daemon waits for an attached TUI to start the Core. Quitting the attached TUI
only disconnects it; the daemon and Core keep running, and `daemon stop`
(or `systemctl --user stop clash-cli`) stops both. The system proxy setting
is saved in `settings.json`, so `p` on an attached TUI survives daemon
restarts.

To run it as a user service, let the CLI write and enable the unit (no root
required):

```bash
./bin/clash-cli daemon install-service
./bin/clash-cli daemon service-status
./bin/clash-cli daemon uninstall-service
loginctl enable-linger "$USER"   # optional: start at boot and keep after logout
```

`install-service` writes `$XDG_CONFIG_HOME/systemd/user/clash-cli.service`
(or `~/.config/systemd/user/...`), runs `systemctl --user daemon-reload`, and
enables and starts the unit. The unit runs the current executable with
`daemon run -start` and the selected `--data-dir`, restarts on failure, and
stops within 15 seconds. Pass `-unit <name>.service` to use another unit name.
`settings set auto-start on|off` performs the same install/uninstall and
records the chosen state. The packaged unit in `contrib/` remains available
for package managers. Stop any in-process TUI before enabling it: both modes
bind the same mixed port. The service needs a socket directory that is owned
by the user and not group/other writable; the default
`$XDG_RUNTIME_DIR/clash-cli` has mode 0700.

The daemon must accept the first-run disclaimer before `daemon run -start`
proxies traffic. Run the TUI once, pass `daemon run -accept-disclaimer`, set
`CLASH_CLI_ACCEPT_DISCLAIMER=1`, or use `daemon install-service
-accept-disclaimer`; the accepted version is stored in `settings.json`.

The default socket is `$XDG_RUNTIME_DIR/clash-cli/daemon.sock` when that
directory is absolute, owned by the current user, and not world-writable;
otherwise `<data-dir>/daemon.sock`. One instance per data directory is
enforced by `<data-dir>/daemon.lock` (the lock file stays in place after
shutdown so a replacement inode cannot appear). Peer credentials restrict
clients to the same uid, `status`/`stop` verify the socket and its directory
before connecting, `daemon.shutdown` stops the service gracefully, and `stop`
waits for the socket and lock to be released, so an immediate `daemon run`
works. Clients can subscribe to `app.subscribe` and receive `event` batches;
the full-screen TUI attaches with `clash-cli --attach` (or
`--daemon-socket <path>`) and drives every page through the control protocol,
including profile/custom-profile editing, settings, rules, rules providers,
and WebDAV backups. The same data commands run through the daemon when it is
reachable: `proxy`, `settings`, `filters`, `backup`, and `webdav` use the control protocol,
as do most `profiles` subcommands. Batch `profiles import`/`update-all` and
profile metadata edits write the catalog directly and are picked up by the
daemon's store watcher. `helper`, `check`, and `restore` stay local.

The wire protocol is version 1. New methods and event types are additive, so
version-1 clients keep working; `daemon.hello` returns the protocol version and
the supported method names so a client can fall back or report an incompatible
daemon. State-changing operations publish `app.settingsChanged`,
`app.profilesChanged` (with the catalog revision), `app.coreState`,
`app.updateFinished`, `app.backupFinished`, and `app.rulesChanged` events.
Attached clients refresh their caches from these events, reload
`settings.json`/`store.json` changes made by other processes, and reconnect
with a full resync if the socket drops. The daemon also owns the subscription
auto-update, remote rule-provider refresh, and scheduled WebDAV backup timers,
so a service with no attached TUI still updates and uploads; the TUI only
displays or triggers them.

The daemon watches connectivity with netlink on Linux (interface polling on
other platforms). When the network moves it calls `network.changed` to clear
the Core DNS cache, subscribes to `route.watch`, republishes `routeChanged` to
attached clients, and the TUI refreshes its proxy view. A service started
without `-start` still waits for an attached TUI to start the Core.

## WebDAV backup and restore

WebDAV settings live in `<data-dir>/webdav.json` with mode `0600`, separately
from `settings.json`:

```json
{
  "url": "https://dav.example.com/remote.php/dav/files/alice",
  "username": "alice",
  "password": "secret",
  "remote_path": "ClashCLI"
}
```

`webdav set` requires `-url` and `-user`. The URL must be `http` or `https`
with a host and without user info, query, or fragment. `-path` is relative to
that URL, defaults to `ClashCLI`, and must not be absolute or contain empty,
`.` or `..` segments. When `-password` is omitted, `webdav set` reads
`CLASH_CLI_WEBDAV_PASSWORD`. The password is stored as plain text in the `0600`
file; `webdav show` prints it redacted, and errors never include it.

```bash
export CLASH_CLI_WEBDAV_PASSWORD=secret
./bin/clash-cli webdav set -url https://dav.example.com/dav -user alice
./bin/clash-cli webdav show
./bin/clash-cli webdav test
```

`webdav test` sends `OPTIONS` to the configured URL. Basic authentication is
sent preemptively; a `401` Digest challenge is answered with MD5, MD5-sess,
SHA-256, or SHA-256-sess including `opaque`, `qop=auth`, and `stale` retry.
Credentials are never sent to a different origin after a redirect.

`backup --webdav` creates the usual archive in a temporary file, sends `MKCOL`
for `remote_path` (`405 Method Not Allowed` means the collection already
exists), and `PUT`s the archive to `<remote_path>/<remote>`. `-remote`
defaults to `clash-cli-backup.zip`; the transfer has a 60-second deadline
and the temporary file is removed afterwards. When an `archive-path` is given,
the archive is written there and kept instead of using a temporary file.

`restore --webdav` downloads `<remote_path>/<remote>` to a temporary file,
validates and restores it exactly like a local `restore`, and removes the
temporary file. It still requires `-yes`. An explicit `archive-path` keeps the
downloaded archive there.

Unsafe remote paths, redirect loops, response bodies over 256 MiB, and
non-success HTTP statuses are reported with a specific message naming the
setting or command to check.

### Scheduled backup

`settings set webdav-backup true` enables background uploads and
`webdav-interval` sets the minimum age in hours (default `24`, range
`1`-`8760`). The TUI checks once a minute and uploads when due; `b` uploads
immediately. A failed upload is retried after 15 minutes rather than every
minute. The last success/failure is recorded in
`<data-dir>/webdav-state.json` (mode `0600`). Automatic backup only uploads;
restores remain explicit.

- `--data-dir` defaults to `$XDG_DATA_HOME/clash-cli` or
  `~/.local/share/clash-cli`.
- `--check` starts the core, prints a status summary, stops it, and exits
  without entering the TUI. It is useful in a non-interactive environment.
- Core output is written to `<data-dir>/core.log` so it does not corrupt the
  terminal screen.

## Subscription updates

Importing or updating an HTTP profile reads the `Subscription-Userinfo`
response header (`upload`, `download`, `total`, and `expire` in Unix seconds)
and stores it in `profiles.json`. Writes from separate CLI/TUI/daemon
processes merge under `<data-dir>/profiles.lock`, so one process no longer
overwrites another's subscription metadata. `profiles list` prints the
used/total traffic and expiry date next to each profile, and the Profiles page
shows the same values.

`settings set auto-update true` is the master switch, and each URL profile also
has its own `auto_update` flag and `auto_update_interval`. `profiles
set-auto-update <name> on|off [hours]` changes those fields. The daemon (or a
standalone TUI) owns the schedule: it checks every URL profile whose policy is
due (falling back to the global `update-interval`, default `24`, allowed range
`1`-`8760`) every 30 seconds, updates them with bounded concurrency, and
reloads the Core only when the active profile changed. `profiles update-all
[-concurrency N]` runs the same batch on demand and reports each failure.
Attempts and failures persist in `scheduler-state.json`, failed runs retry
after 15 minutes, and updates never overlap with another update or a manual
update. Attached TUIs and CLI clients only display or trigger the work.

`profiles import` accepts several sources at once, rejects a subscription URL
that is already imported, and uses `label=` (or the response
`Content-Disposition` filename, or the URL/file stem) as the label. Gzip and
zlib bodies are decoded even when the server does not send a
`Content-Encoding`. Age-encrypted armored bodies are decrypted through the Core
with the profile's stored `age_secret_key`.

Proxy group selections are stored per profile in `store.json`. Switching
profiles therefore no longer carries the previous profile's node choices into
the new configuration; a schema-3 `settings.selected_map` is migrated into the
active profile once.

## Backup contents

`backup` writes a zip archive containing `settings.json`, `profiles.json`,
`store.json` when present, `profiles/*.yaml`, and a manifest with the format
version and creation time. It excludes `core.log`, `config.yaml`, `webdav.json`,
`webdav-state.json`, and `responses/`; the archive path must not be a symlink.
`restore` refuses to run without `-yes`, validates the whole archive in a
temporary directory (including the catalog schema, references, and every
profile source), holds the catalog lock across extraction and the directory
swap, and only then replaces the data directory; a malformed archive leaves
the existing data untouched. Restored files are created with mode `0600`, and
files that are not part of the backup (`core.log`, `config.yaml`,
`responses/`) are kept.

`restore -profiles-only` leaves `settings.json` alone and merges the archive's
profiles, profile sources, and catalog collections (groups, rules, proxies,
proxy providers, dialers, rule providers) into the live data directory. The
`-strategy` flag controls conflicts:

- `compatible` (default): entries with the same ID are replaced by the backup,
  entries missing from the backup are kept, and a conflicting profile label is
  renamed with a ` (restored)` suffix. Provider label conflicts are rejected;
  use `override`.
- `override`: the archive's catalog collections replace the live ones, so
  entries that are not in the backup disappear. Profiles are re-pointed at
  their standard `profiles/<id>.yaml` sources. If the active profile no longer
  exists, the active selection is cleared.

A profiles-only restore needs an archive with `store.json`; older archives
must use a full restore. When a daemon serves the same data directory, the
`restore` command uses the daemon control protocol, which stops the
subscription/resource scheduler and holds the lifecycle lock for the merge;
otherwise the command runs locally. Run `restore --webdav` locally; it
supports the same two flags.

## Disclaimer

On the first interactive start, the TUI prints the disclaimer and requires
`agree` before it opens; anything else exits without starting the Core. The
accepted version (`app.DisclaimerVersion`, currently 1) is stored in
`settings.json` and an upgrade that raises the version asks again. Unattended
installs can accept with `-accept-disclaimer` or
`CLASH_CLI_ACCEPT_DISCLAIMER=1`; `check` and `daemon run` never prompt and
require one of those when the version is not accepted. `daemon
install-service -accept-disclaimer` accepts before writing the unit.

## Updates

`update check` asks the GitHub releases API for the latest tag, falls back to
the `/releases/latest` redirect when the API is rate-limited or unreachable,
and compares versions semantically (`v0.2.0-rc.1` is older than `v0.2.0`).
It prints the current and latest versions, the release URL, the asset matching
the host, and install instructions. `update download` fetches that asset,
verifies the published `<asset>.sha256` (or `SHA256SUMS` entry) with SHA-256,
and refuses to keep a file that does not match. Static binaries have no
published checksum; `-no-verify` is required for those. Use `-asset` to pick a
different release file, `-o` to choose the destination, and `-force` to
download when the current build already matches.

```bash
./bin/clash-cli update check
./bin/clash-cli update download -o ~/Downloads
```

## Connectivity and routes

The local TUI and the daemon watch the host network. Linux uses a netlink
socket subscribed to link and address groups and falls back to polling
interfaces every two seconds; macOS and other platforms poll interfaces until
a native reachability watcher is added. Changes are debounced for 200 ms, then
reported to the Core with `network.changed`, which clears its DNS cache. The
host epoch in published route events lets probes tell that the network moved
even when the Core route version did not change.

While the Core is running, the app subscribes to `route.watch` and republishes
`routeChanged` as `app.routeChanged` to attached clients; the TUI refreshes its
proxy groups and notices the new route version. `proxy ip` and `proxy
services` refresh the route before probing, then call `route.check` with the
probe's route hits; when the route moved during the probe, the output says so
instead of presenting a stale exit. `traffic.reset` is called after a
successful start and on stop, so TOTAL matches one Core run, as in the GUI.

## Resource auto-update

The scheduler refreshes remote rule providers whose URL is `http` or `https`
at most once per `geo-update-interval` (default 24 hours, matching the GUI's
resource cadence). Local file providers are never fetched. Attempts, errors,
and successful refresh times are stored per provider ID in
`scheduler-state.json`; a failed refresh retries after 15 minutes instead of
on every tick, and runs are serialized so two ticks cannot sync at once.
Successful syncs update the catalog and reload the running Core; attached
clients see the resulting catalog/rules events. Geo databases are deliberately
not scheduled here: the Core owns `geo-auto-update`, `geo-update-interval`, and
the geo URLs, and `geo update` remains the on-demand command.

## Data layout

```text
<data-dir>/
├── config.yaml        generated runtime config for the Core
├── settings.json      app settings
├── webdav.json        WebDAV backup settings (0600)
├── webdav-state.json  scheduled backup state (0600)
├── scheduler-state.json  profile, resource, and backup run state (0600)
├── profiles.json      subscription metadata
├── profiles.lock      subscription metadata write lock
├── store.json         schema-6 profile/group/rule/proxy/provider/script catalog (0600)
├── core.log           Core log output
├── GEOIP.metadb       geo databases seeded from the packaged assets
├── GEOIP.dat
├── GEOSITE.dat
├── ASN.mmdb
├── responses/         spilled large Core responses (transient)
├── providers/         confined proxy/rule provider files
│   ├── proxies/
│   └── rules/
└── profiles/
    └── <id>.yaml
```

## Keys

| Key | Action |
| --- | --- |
| `1`-`9`, `0` | jump to a page and focus its content (`0` opens Providers) |
| `↑`/`↓`, `j`/`k` | menu focus: switch page; page focus: move selection |
| `enter`, `→` | open the focused menu page |
| `esc` | return to the menu (also closes help or an input) |
| `tab`, `shift+tab` | next / previous page |
| `←`/`→`, `h`/`l` | Proxies: switch Groups/Nodes level; Settings: change value; other pages: `←` returns to the menu |
| `enter` | activate profile / open the node level / select node |
| `g` / `G` | first / last entry in the focused level |
| `s` | start / stop Core |
| `p` | toggle system proxy |
| `r` | reload active profile |
| `i` | import profile |
| `b` | upload a WebDAV backup now |
| `t` / `T` | test node / group (per-group `test-url` when set) |
| `/` | search proxies, connections, DNS queries, or logs |
| `S` / `f` / `J` (Proxies) | cycle delay/name sort / hide timeouts / jump to the active node |
| `F` (Proxies) | open the filter preset manager |
| `a` (Proxies) | add the selected plain or provider node to local proxies |
| `f` / `S` / `v` (Connections) | filter, sort, and group menus |
| `R` (Connections) | switch the live and recent request feeds |
| `enter` (Connections/DNS) | open the detail overlay |
| `h` / `d` (Connections detail) | copy host / destination with OSC52 |
| `x` / `X` | close selected / all connections |
| `x` (Profiles) | open the Scripts overlay |
| `l` (Logs) | toggle exact log levels |
| `E` (Logs) | export the visible logs to the data directory |
| `F` (DNS) | type/initiator/cache/rcode filter menu |
| `c` / `l` / `f` | clear logs or DNS queries and the Core DNS cache / level / follow |
| `enter` (IP) / `c` (IP) | check outbound IP / enabled service unlock |
| `t` (IP) / `v` (IP) | retry the selected service / manage enabled services |
| `e` (DNS) | edit the active profile's DNS overrides |
| `u` / `d` | update / delete profile |
| `e` | edit a file profile or a custom profile document |
| `c` (Profiles) | create a custom profile |
| `l` (Profiles) | import a share link into a new custom profile |
| `L` (Profiles) | add or replace a proxy in the selected custom profile from a share link |
| `y` (Proxies) | show the selected node's share link |
| `o` | external runtime providers overlay |
| `a` / `i` (Providers) | add a rule provider URL / import a rule provider file |
| `e` / `u` (Providers) | edit the selected rule provider's label / URL |
| `s` / `p` (Providers) | sync / preview the selected rule provider |
| `J` / `K` (Providers) | move the selected rule provider down / up |
| `d` (Providers) | remove the selected rule provider (checked for references) |
| `u` (Settings) | update all geo databases |
| `?` | help |
| `q` / `Q` / `ctrl+c` / `ctrl+d` | quit |

Settings rows change immediately with `←`/`→` or `enter`; the text fields
(mixed port, test URL, delay timeout, update interval, WebDAV interval, geo
update interval, and the four geo URLs) open an input line and save with
`enter`. `u` on Settings updates MMDB, ASN, GEOIP, and GEOSITE; progress
arrives through the Core's `geoUpdate` events and is shown in the footer.

On the Proxies page the Groups level is on the left and the Nodes level on the
right. `←`/`→` move between the two levels, `↑`/`↓` move inside the focused
level, and `enter` on the Groups level opens the Nodes level. On a URL-test or
fallback group `enter` pins a node, and entering the pinned node again clears
the pin; load-balance groups cannot be pinned. Nodes show their type and the
pinned node carries a `pin` marker. `←` on the Groups
level returns focus to the main menu. The focused row and menu item use the
accent highlight; the current item in the unfocused level keeps a dimmer
highlight.

On every other single-level page (Connections, Logs, Profiles, DNS, Rules, IP,
Providers) `←` returns to the main menu. Settings is the exception: `←`/`→`
adjust the selected value, so use `esc` to return to the menu there.

Dashboard rows are selectable: `→`/`enter` moves focus from the menu into the
overview, `↑`/`↓` move between rows, and `enter` acts on the selected row:
STATUS starts or stops the core, PROFILE activates the next profile, MODE
cycles rule/global/direct, LOG cycles the level, SYSTEM toggles the system
proxy (the same action as `p`), OUTBOUND rechecks the exit address, and MEMORY
opens the memory detail view with `r` to release memory. LISTEN, TRAFFIC,
TOTAL, and DATA are informational. `←`/`esc` returns to the menu.

`q` (also `Q`), `ctrl+c`, or `ctrl+d` quits. `esc` only returns to the menu
and does not exit.

## IP quality

The IP page uses the selected proxy from the Proxies page. `enter` asks the
core for the outbound IP through that proxy (Cloudflare trace, ip.sb, ipinfo,
ipwho.is, geojs, country.is, ipquery, and ident.me are raced) and shows the
address, country, quality type, level, organization, ASN, flags, source,
delay, and route chain. Quality lookups are cached for three days, and a failed
lookup is retried after five minutes. `hide-ip` masks the address everywhere
it is shown. `c` runs the enabled service checks (Google, GitHub, YouTube,
ChatGPT, Claude, Gemini, Netflix, Disney+, Prime Video, Spotify, TikTok,
Discord, and Bilibili), resolves each service's outbound node/IP, and shows
status, region, delay, route, chain, and hits; `t` retries the selected service
and `v` opens the service manager (enable, disable, and reorder).

The same probes are scriptable:

```bash
./bin/clash-cli proxy ip
./bin/clash-cli proxy ip DIRECT
./bin/clash-cli proxy services
./bin/clash-cli proxy services DIRECT
```

The scripts build the active profile for inspection without starting
listeners; probes pinned to a node go through that proxy directly.

## System proxy

- Linux: GNOME, Cinnamon, Budgie, Unity, and MATE use `gsettings`; KDE uses
  `kwriteconfig6`/`kwriteconfig5` and notifies KIO.
- macOS: `networksetup` enables the web, secure-web, and SOCKS proxies on every
  enabled network service and sets the bypass domains.
- The default bypass list covers loopback, `.local`, and private ranges.
- The proxy is cleared only when this run applied it, so an unrelated manual
  proxy setting is not overwritten on exit.
