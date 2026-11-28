#!/usr/bin/env bash
# User-level (no sudo) install of the bundle produced by macos/build.sh as a
# LaunchAgent. Re-running upgrades the binaries in place and keeps the data.
#
#   LABEL            LaunchAgent label            (default com.github.3x-ui)
#   INSTALL_DIR      app dir   (default ~/Library/Application Support/x-ui/app)
#   DATA_DIR         db dir    (default ~/Library/Application Support/x-ui)
#   LOG_DIR          log dir   (default ~/Library/Logs/x-ui)
#   SRC              bundle to install (default <repo>/build-macos)
#   XUI_PORT         persist this panel port before the first start
#   XUI_USERNAME / XUI_PASSWORD   persist initial credentials before the first start
#   XUI_WEB_BASE_PATH             persist the web base path (e.g. /admin/)
#   XUI_LISTEN       persist the panel listen IP (127.0.0.1 when fronted by a tunnel)
#   XUI_XRAY_BINARY  use an external Xray-core (e.g. /opt/homebrew/bin/xray)
#   XUI_PORT_ENV=1   also pin XUI_PORT in the plist (runtime override, see README)
#   NO_START=1       install and render the plist, but do not bootstrap it
#   ENV_FILE         env file for `x-ui <subcommand>`; written only for the default
#                    DATA_DIR (the binary only loads the default path), empty = skip
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
SUPPORT_DIR="$HOME/Library/Application Support/x-ui"
LABEL=${LABEL:-com.github.3x-ui}
INSTALL_DIR=${INSTALL_DIR:-$SUPPORT_DIR/app}
DATA_DIR=${DATA_DIR:-$SUPPORT_DIR}
LOG_DIR=${LOG_DIR:-$HOME/Library/Logs/x-ui}
SRC=${SRC:-$ROOT/build-macos}
XUI_PORT=${XUI_PORT:-}
XUI_USERNAME=${XUI_USERNAME:-}
XUI_PASSWORD=${XUI_PASSWORD:-}
XUI_WEB_BASE_PATH=${XUI_WEB_BASE_PATH:-}
XUI_LISTEN=${XUI_LISTEN:-}
XUI_XRAY_BINARY=${XUI_XRAY_BINARY:-}
XUI_PORT_ENV=${XUI_PORT_ENV:-0}
NO_START=${NO_START:-0}
PLIST="$HOME/Library/LaunchAgents/$LABEL.plist"
# A custom DATA_DIR (second instance) must not clobber the default instance's env file.
if [ "$DATA_DIR" = "$SUPPORT_DIR" ]; then
    ENV_FILE=${ENV_FILE-$SUPPORT_DIR/x-ui.env}
else
    ENV_FILE=${ENV_FILE-}
fi
DOMAIN="gui/$(id -u)"

log() { printf '==> %s\n' "$*"; }

[ -x "$SRC/x-ui" ] || { echo "install.sh: $SRC/x-ui not found; run macos/build.sh first" >&2; exit 1; }
if [ -n "$XUI_XRAY_BINARY" ]; then
    case $XUI_XRAY_BINARY in /*) ;; *) echo "install.sh: XUI_XRAY_BINARY must be an absolute path" >&2; exit 1 ;; esac
    [ -x "$XUI_XRAY_BINARY" ] || { echo "install.sh: XUI_XRAY_BINARY=$XUI_XRAY_BINARY is not executable" >&2; exit 1; }
elif [ ! -x "$SRC/bin/xray-darwin-arm64" ]; then
    echo "install.sh: $SRC/bin/xray-darwin-arm64 missing and XUI_XRAY_BINARY unset" >&2; exit 1
fi

# Stop only our own agent before replacing its binary.
if launchctl print "$DOMAIN/$LABEL" >/dev/null 2>&1; then
    log "stopping $LABEL"
    launchctl bootout "$DOMAIN/$LABEL"
fi

log "installing into $INSTALL_DIR"
mkdir -p "$INSTALL_DIR/bin" "$DATA_DIR" "$LOG_DIR" "$HOME/Library/LaunchAgents"
install -m 0755 "$SRC/x-ui" "$INSTALL_DIR/x-ui"
if [ -d "$SRC/bin" ]; then
    # Only the shipped files; bin/config.json written by the panel is kept.
    for f in "$SRC"/bin/*; do
        [ -f "$f" ] && cp -p "$f" "$INSTALL_DIR/bin/"
    done
fi
xattr -dr com.apple.quarantine "$INSTALL_DIR" 2>/dev/null || true

# The panel and every `x-ui <subcommand>` load this file (main.go loadServiceEnvFile).
if [ -n "$ENV_FILE" ]; then
    log "writing $ENV_FILE"
    mkdir -p "$(dirname "$ENV_FILE")"
    {
        echo "XUI_BIN_FOLDER=\"$INSTALL_DIR/bin\""
        echo "XUI_DB_FOLDER=\"$DATA_DIR\""
        echo "XUI_LOG_FOLDER=\"$LOG_DIR\""
        [ -n "$XUI_XRAY_BINARY" ] && echo "XUI_XRAY_BINARY=\"$XUI_XRAY_BINARY\""
    } > "$ENV_FILE"
    chmod 0600 "$ENV_FILE"
else
    log "custom DATA_DIR: not writing $SUPPORT_DIR/x-ui.env (the plist carries the paths; export XUI_DB_FOLDER etc. for manual 'x-ui setting' calls)"
fi

# Initial settings go into the DB before the first start, through the CLI.
SETTING_ARGS=()
[ -n "$XUI_PORT" ] && SETTING_ARGS+=(-port "$XUI_PORT")
[ -n "$XUI_USERNAME" ] && SETTING_ARGS+=(-username "$XUI_USERNAME")
[ -n "$XUI_PASSWORD" ] && SETTING_ARGS+=(-password "$XUI_PASSWORD")
[ -n "$XUI_WEB_BASE_PATH" ] && SETTING_ARGS+=(-webBasePath "$XUI_WEB_BASE_PATH")
[ -n "$XUI_LISTEN" ] && SETTING_ARGS+=(-listenIP "$XUI_LISTEN")
if [ ${#SETTING_ARGS[@]} -gt 0 ]; then
    log "applying initial settings (${SETTING_ARGS[*]//$XUI_PASSWORD/***})"
    (cd "$INSTALL_DIR" && XUI_BIN_FOLDER="$INSTALL_DIR/bin" XUI_DB_FOLDER="$DATA_DIR" XUI_LOG_FOLDER="$LOG_DIR" \
        ./x-ui setting "${SETTING_ARGS[@]}")
fi

xml_escape() { printf '%s' "$1" | sed -e 's/&/\&amp;/g' -e 's/</\&lt;/g' -e 's/>/\&gt;/g' -e 's/|/\&#124;/g'; }
PORT_ENV=""
[ "$XUI_PORT_ENV" = 1 ] && PORT_ENV="$XUI_PORT"
log "rendering $PLIST"
sed -e "s|@@LABEL@@|$(xml_escape "$LABEL")|g" \
    -e "s|@@INSTALL_DIR@@|$(xml_escape "$INSTALL_DIR")|g" \
    -e "s|@@DATA_DIR@@|$(xml_escape "$DATA_DIR")|g" \
    -e "s|@@LOG_DIR@@|$(xml_escape "$LOG_DIR")|g" \
    -e "s|@@XUI_XRAY_BINARY@@|$(xml_escape "$XUI_XRAY_BINARY")|g" \
    -e "s|@@XUI_PORT_ENV@@|$(xml_escape "$PORT_ENV")|g" \
    "$ROOT/macos/com.github.3x-ui.plist.template" > "$PLIST"
plutil -lint "$PLIST" >/dev/null

if [ "$NO_START" = 1 ]; then
    log "NO_START=1: not starting. Later: launchctl bootstrap $DOMAIN \"$PLIST\""
    exit 0
fi
log "starting $LABEL"
launchctl bootstrap "$DOMAIN" "$PLIST"
launchctl kickstart -k "$DOMAIN/$LABEL"
log "started. Logs: $LOG_DIR  Settings: (cd \"$INSTALL_DIR\" && ./x-ui setting -show)"
