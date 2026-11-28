#!/usr/bin/env bash
# Build a darwin/arm64 3x-ui bundle into build-macos/: the panel binary plus
# bin/xray-darwin-arm64, geoip.dat and geosite.dat from the official Xray release.
#
#   XRAY_VERSION=v26.11.9   pin the Xray-core release (default: latest)
#   XRAY_ZIP=/path/to.zip   use a pre-downloaded Xray-macos-arm64-v8a.zip
#                           (its SHA256 is checked against "<zip>.dgst")
#   --frontend              rebuild the frontend even if internal/web/dist exists
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
OUT="$ROOT/build-macos"
XRAY_VERSION=${XRAY_VERSION:-latest}
XRAY_ZIP=${XRAY_ZIP:-}
XRAY_ASSET="Xray-macos-arm64-v8a.zip"
BUILD_FRONTEND=0

for arg in "$@"; do
    case $arg in
        --frontend) BUILD_FRONTEND=1 ;;
        -h|--help) sed -n '2,8p' "$0"; exit 0 ;;
        *) echo "build.sh: unknown argument '$arg'" >&2; exit 2 ;;
    esac
done

log() { printf '==> %s\n' "$*"; }

# --- frontend ---------------------------------------------------------------
if [ "$BUILD_FRONTEND" = 1 ] || [ ! -f "$ROOT/internal/web/dist/index.html" ]; then
    log "building frontend (npm ci && npm run build)"
    (cd "$ROOT/frontend" && npm ci && npm run build)
else
    log "frontend already built (internal/web/dist/index.html present); pass --frontend to rebuild"
fi

# --- panel binary -------------------------------------------------------------
mkdir -p "$OUT/bin"
log "building x-ui for darwin/arm64 (CGO_ENABLED=1)"
(cd "$ROOT" && CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 go build -ldflags "-s -w" -o "$OUT/x-ui" .)

# --- Xray-core ----------------------------------------------------------------
sha256_of_dgst() {
    # Xray's .dgst files carry one "SHA2-256= <hex>" line.
    sed -n 's/^SHA2-256= *\([0-9a-fA-F]*\).*/\1/p' "$1" | head -n 1 | tr 'A-F' 'a-f'
}

verify_zip() {
    local zip=$1 dgst=$2 want got
    want=$(sha256_of_dgst "$dgst")
    [ -n "$want" ] || { echo "build.sh: no SHA2-256 line in $dgst" >&2; exit 1; }
    got=$(shasum -a 256 "$zip" | cut -d' ' -f1)
    if [ "$got" != "$want" ]; then
        echo "build.sh: SHA256 mismatch for $zip" >&2
        echo "  expected $want" >&2
        echo "  actual   $got" >&2
        exit 1
    fi
    log "SHA256 verified for $(basename "$zip")"
}

CACHE="$OUT/.cache"
mkdir -p "$CACHE"
if [ -n "$XRAY_ZIP" ]; then
    [ -f "$XRAY_ZIP" ] || { echo "build.sh: XRAY_ZIP=$XRAY_ZIP does not exist" >&2; exit 1; }
    [ -f "$XRAY_ZIP.dgst" ] || { echo "build.sh: $XRAY_ZIP.dgst is required to verify the archive" >&2; exit 1; }
    ZIP="$XRAY_ZIP"
    DGST="$XRAY_ZIP.dgst"
else
    if [ "$XRAY_VERSION" = latest ]; then
        XRAY_VERSION=$(curl -fsSIL -o /dev/null -w '%{url_effective}' "https://github.com/XTLS/Xray-core/releases/latest" | sed 's#.*/tag/##')
        [ -n "$XRAY_VERSION" ] || { echo "build.sh: could not resolve the latest Xray-core release" >&2; exit 1; }
    fi
    ZIP="$CACHE/$XRAY_VERSION-$XRAY_ASSET"
    DGST="$ZIP.dgst"
    BASE="https://github.com/XTLS/Xray-core/releases/download/$XRAY_VERSION"
    if [ ! -f "$ZIP" ] || [ ! -f "$DGST" ]; then
        log "downloading Xray-core $XRAY_VERSION"
        curl -fL --retry 5 --retry-delay 3 -o "$ZIP" "$BASE/$XRAY_ASSET"
        curl -fL --retry 5 --retry-delay 3 -o "$DGST" "$BASE/$XRAY_ASSET.dgst"
    else
        log "using cached Xray-core $XRAY_VERSION"
    fi
fi
verify_zip "$ZIP" "$DGST"

STAGE=$(mktemp -d "${TMPDIR:-/tmp}/xui-xray.XXXXXX")
trap 'rm -rf "$STAGE"' EXIT
unzip -q -o "$ZIP" xray geoip.dat geosite.dat -d "$STAGE"
install -m 0755 "$STAGE/xray" "$OUT/bin/xray-darwin-arm64"
install -m 0644 "$STAGE/geoip.dat" "$OUT/bin/geoip.dat"
install -m 0644 "$STAGE/geosite.dat" "$OUT/bin/geosite.dat"

# The Linux/Windows release archives also bundle the MTProto (mtg-multi) and
# TUIC sidecars. Neither publishes a darwin build, so those inbound types are
# unavailable here; the panel starts and runs every Xray-backed protocol without them.
log "skipping mtg-multi / tuic-server sidecars (no darwin builds)"

log "done: $OUT"
ls -l "$OUT" "$OUT/bin"
"$OUT/bin/xray-darwin-arm64" -version | head -n 1
