# 3x-ui on macOS (Apple Silicon) / macOS 移植说明

A thin darwin/arm64 port: the panel runs as a **user LaunchAgent** (no sudo),
keeps its data under `~/Library`, and can drive either the bundled Xray-core or
an external one such as Homebrew's. Everything macOS-specific lives in this
directory; the Go changes are limited to darwin defaults in `internal/config`
and the `XUI_XRAY_BINARY` override.

轻量移植：面板以**用户级 LaunchAgent** 运行（无需 sudo），数据放在 `~/Library` 下，
可使用自带的 Xray-core，也可以指向 Homebrew 安装的 xray。

Not available on macOS: MTProto (`mtg-multi`) and TUIC sidecars (no darwin
builds), fail2ban IP limits, the in-panel **panel** self-update (Linux only) and
the systemd "syslog" log view. Everything Xray-backed works.

## Build / 构建

```sh
./macos/build.sh                    # frontend (if missing) + x-ui + latest Xray-core
XRAY_VERSION=v26.11.9 ./macos/build.sh
XRAY_ZIP=/tmp/xui-dl/xray.zip ./macos/build.sh   # pre-downloaded zip (+ .zip.dgst beside it)
./macos/build.sh --frontend         # force a frontend rebuild
```

Output: `build-macos/x-ui`, `build-macos/bin/{xray-darwin-arm64,geoip.dat,geosite.dat}`.
The Xray archive's SHA256 is verified against the release `.dgst` file.
Needs Go 1.27 with a C compiler (CGo SQLite), Node 26, `curl`, `unzip`.

## Install / 安装 (no sudo)

```sh
./macos/install.sh
# first-time settings and an external Xray; XUI_LISTEN=127.0.0.1 keeps the
# panel off the LAN when a tunnel (cloudflared, ssh -L) fronts it:
XUI_PORT=20053 XUI_LISTEN=127.0.0.1 XUI_USERNAME=admin XUI_PASSWORD='…' \
XUI_XRAY_BINARY=/opt/homebrew/bin/xray ./macos/install.sh
```

What it does: copies `build-macos/` to `INSTALL_DIR`, creates the data/log dirs,
strips the quarantine xattr, writes `~/Library/Application Support/x-ui/x-ui.env`
(so `x-ui setting …` finds the same DB; only for the default `DATA_DIR`, see
`ENV_FILE`), applies `XUI_PORT` / `XUI_LISTEN` / `XUI_USERNAME` /
`XUI_PASSWORD` / `XUI_WEB_BASE_PATH` through `x-ui setting` **before** the first
start, renders the plist into `~/Library/LaunchAgents/`, then
`launchctl bootstrap gui/$UID` + `kickstart`. Re-running upgrades in place.

| knob | default |
| --- | --- |
| `LABEL` | `com.github.3x-ui` |
| `INSTALL_DIR` | `~/Library/Application Support/x-ui/app` |
| `DATA_DIR` | `~/Library/Application Support/x-ui` (`x-ui.db`, node token key) |
| `LOG_DIR` | `~/Library/Logs/x-ui` (`3xui.log`, `launchd.*.log`) |
| `SRC` | `<repo>/build-macos` |
| `XUI_PORT`, `XUI_USERNAME`, `XUI_PASSWORD`, `XUI_WEB_BASE_PATH` | unset (persisted via CLI when given) |
| `XUI_LISTEN` | unset = all interfaces; persisted via `x-ui setting -listenIP`. Use `127.0.0.1` when a tunnel fronts the panel |
| `ENV_FILE` | `~/Library/Application Support/x-ui/x-ui.env` for the default `DATA_DIR`, otherwise unset = not written (a second instance must not clobber the first one's file; the plist already carries the paths). Only the default path is auto-loaded by `x-ui` |
| `XUI_XRAY_BINARY` | unset = bundled `bin/xray-darwin-arm64` |
| `XUI_PORT_ENV=1` | also pin `XUI_PORT` in the plist (runtime override; the UI port setting is then ignored) |
| `NO_START=1` | install + render only |

Manage: `launchctl kickstart -k gui/$UID/com.github.3x-ui` (restart),
`launchctl bootout gui/$UID/com.github.3x-ui` (stop),
`cd "$INSTALL_DIR" && ./x-ui setting -show`.

## Uninstall / 卸载

```sh
./macos/uninstall.sh          # keeps DATA_DIR and LOG_DIR
./macos/uninstall.sh --purge  # also deletes the database, logs and x-ui.env
```

Pass the same `LABEL` / `INSTALL_DIR` / `DATA_DIR` / `LOG_DIR` as at install
time; a custom `DATA_DIR` leaves the default instance's `x-ui.env` alone.

## Env vars / 环境变量 (darwin defaults)

| var | darwin default | note |
| --- | --- | --- |
| `XUI_DB_FOLDER` | `~/Library/Application Support/x-ui` | |
| `XUI_LOG_FOLDER` | `~/Library/Logs/x-ui` | |
| `XUI_BIN_FOLDER` | `bin` (relative to the working dir) | the plist sets `INSTALL_DIR/bin` |
| `XUI_NODE_TOKEN_KEY_FILE` | `<XUI_DB_FOLDER>/node_token_key.json` | |
| `XUI_XRAY_BINARY` | unset | absolute path to an external Xray-core; all platforms |
| `XUI_PORT` | unset | runtime-only panel port override |
| env file | `~/Library/Application Support/x-ui/x-ui.env` | loaded by the panel and every `x-ui` subcommand; for a custom `DATA_DIR` export `XUI_DB_FOLDER` etc. before manual `x-ui setting` calls |

`XUI_*` env always wins over the defaults; Linux and Windows behaviour is unchanged.

## Using Homebrew's xray / 使用 Homebrew 的 xray

Set `XUI_XRAY_BINARY=/opt/homebrew/bin/xray` (install.sh knob, plist, or the env
file). The panel then launches that binary with its own generated
`bin/config.json` and exports `XRAY_LOCATION_ASSET=<XUI_BIN_FOLDER>` to the
child (unless already set) so `geoip:`/`geosite:` rules resolve against the
bundled `.dat` files. The in-panel "update Xray" action is refused while the
override is set — update it with `brew upgrade xray` instead. The Homebrew
`sh.brew.xray` service itself is never touched: the panel runs its **own** xray
process from the same binary.

## Import an existing Xray config / 导入现有配置

```sh
/usr/bin/python3 macos/import-xray-config.py --dry-run                 # default: the vless+ws inbound
/usr/bin/python3 macos/import-xray-config.py \
  --base-url http://127.0.0.1:20053 --username admin \
  --listen 127.0.0.1 --port 20000 --remark vless-ws-test
```

Stdlib-only, Python 3.9+. Reads `/opt/homebrew/etc/xray/config.json`
(override with `--config`) read-only, logs in through `/login` with a CSRF
token, and creates **one panel inbound per selected source inbound** with the
same protocol, clients (`id`, `email`, `flow`), WebSocket path/Host headers,
`decryption`, `sniffing` and listen address. Selection: `--tag`, `--index`, or
`--protocol`/`--network any`. `--listen`/`--port`/`--remark` override the
target. If an inbound with the same port or remark already exists it is
reported and skipped unless `--replace` (delete + add). The password comes from
`--password`, `XUI_PASSWORD` or a prompt; `--web-base-path` / `XUI_WEB_BASE_PATH`
for a non-root panel path; `--two-factor` for TOTP. Secrets are never printed:
`--dry-run` masks ids, passwords, keys, seeds, `shortIds` and the ws path
(`12****`) and the final report lists
`email  sha256(id)[:12]` per client.

## Test on other ports first / 先在其他端口验证

The production xray (Homebrew service, ports 10000/10085) keeps running; the
panel's own xray runs beside it on different ports:

```sh
XUI_PORT=20053 XUI_USERNAME=admin XUI_PASSWORD='…' \
XUI_XRAY_BINARY=/opt/homebrew/bin/xray ./macos/install.sh
/usr/bin/python3 macos/import-xray-config.py --base-url http://127.0.0.1:20053 \
  --username admin --listen 127.0.0.1 --port 20000 --remark vless-ws-test
# point a client (or curl through the cloudflared/ws path) at 127.0.0.1:20000,
# check ~/Library/Logs/x-ui/3xui.log, then move the real port over when happy.
```
