#!/usr/bin/env bash
# Remove the LaunchAgent and app dir installed by macos/install.sh.
# Data (DB, logs, env file) is kept unless --purge is given.
# Knobs: LABEL, INSTALL_DIR, DATA_DIR, LOG_DIR, ENV_FILE (same defaults as install.sh).
set -euo pipefail

SUPPORT_DIR="$HOME/Library/Application Support/x-ui"
LABEL=${LABEL:-com.github.3x-ui}
INSTALL_DIR=${INSTALL_DIR:-$SUPPORT_DIR/app}
DATA_DIR=${DATA_DIR:-$SUPPORT_DIR}
LOG_DIR=${LOG_DIR:-$HOME/Library/Logs/x-ui}
PLIST="$HOME/Library/LaunchAgents/$LABEL.plist"
# Mirrors install.sh: a custom DATA_DIR never wrote (so never removes) the default env file.
if [ "$DATA_DIR" = "$SUPPORT_DIR" ]; then
    ENV_FILE=${ENV_FILE-$SUPPORT_DIR/x-ui.env}
else
    ENV_FILE=${ENV_FILE-}
fi
DOMAIN="gui/$(id -u)"
PURGE=0
for arg in "$@"; do
    case $arg in
        --purge) PURGE=1 ;;
        *) echo "uninstall.sh: unknown argument '$arg'" >&2; exit 2 ;;
    esac
done

log() { printf '==> %s\n' "$*"; }
safe_rm() {
    case $1 in
        ""|/|"$HOME"|"$HOME/") echo "uninstall.sh: refusing to remove '$1'" >&2; exit 1 ;;
    esac
    [ -e "$1" ] && { log "removing $1"; rm -rf "$1"; }
    return 0
}

if launchctl print "$DOMAIN/$LABEL" >/dev/null 2>&1; then
    log "stopping $LABEL"
    launchctl bootout "$DOMAIN/$LABEL"
fi
[ -f "$PLIST" ] && { log "removing $PLIST"; rm -f "$PLIST"; }
safe_rm "$INSTALL_DIR"

if [ "$PURGE" = 1 ]; then
    [ -n "$ENV_FILE" ] && [ -f "$ENV_FILE" ] && { log "removing $ENV_FILE"; rm -f "$ENV_FILE"; }
    safe_rm "$DATA_DIR"
    safe_rm "$LOG_DIR"
else
    log "kept data in $DATA_DIR and logs in $LOG_DIR (use --purge to delete)"
fi
