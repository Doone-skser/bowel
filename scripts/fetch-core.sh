#!/usr/bin/env bash
# Downloads the mihomo core for this machine (or $GOOS/$GOARCH) from the
# official MetaCubeX release into resources/<os>-<arch>/bin/, where MyGo
# picks it up as a platform resource. Then the core's notices and the geo
# data, which every platform's app carries.
#
# GOOS=android: the notices and the geo data alone. Android's core is built
# from source and patched (mobile/android/build.sh), not downloaded, and
# its notices say so. GOOS=ios: the same; iOS's core is a library in the
# VPN extension.
set -euo pipefail
OS="${GOOS:-$(go env GOOS)}"
ARCH="${GOARCH:-$(go env GOARCH)}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
if [ "$OS" = android ]; then
  # The version build.sh builds, so the notices name what the app runs.
  VERSION="${MIHOMO_VERSION:-$(sed -n 's/^MIHOMO_VERSION=//p' "$ROOT/mobile/android/build.sh")}"
elif [ "$OS" = ios ]; then
  # The version the VPN extension links (mobile/bridge/tunnel).
  VERSION="${MIHOMO_VERSION:-$(awk '$1 == "github.com/metacubex/mihomo" { print $2 }' "$ROOT/mobile/bridge/go.mod")}"
else
  VERSION="${MIHOMO_VERSION:-v1.19.35}"
fi
DEST="$ROOT/resources/$OS-$ARCH/bin"

# fetch <repo> <tag> <asset> <file>: the release download URL can answer 504
# while GitHub's API serves the same file, so the gh CLI is the fallback.
fetch() {
  echo "fetching $1 $2 $3"
  curl -fL --retry 3 -o "$4" "https://github.com/$1/releases/download/$2/$3" && return
  command -v gh >/dev/null || return 1
  echo "direct download failed; trying the GitHub API"
  gh release download "$2" --repo "$1" --pattern "$3" --output "$4" --clobber
}

# fetch_geo puts the geo data the rules need (GEOSITE / GEOIP) in
# resources/geo, so the first start works offline: the app copies it next
# to the core's config once (App.copyGeo).
fetch_geo() {
  local geo="$ROOT/resources/geo" f src dst
  mkdir -p "$geo"
  for f in "geosite.dat:GeoSite.dat" "geoip-lite.dat:GeoIP.dat"; do
    src="${f%%:*}"; dst="${f##*:}"
    if [ ! -s "$geo/$dst" ]; then
      fetch MetaCubeX/meta-rules-dat latest "$src" "$geo/$dst"
    fi
  done
  ls -la "$geo"
}

# fetch_source <url> <api path> <file>: like fetch, for files outside a release.
fetch_source() {
  curl -fL --retry 3 -o "$3" "$1" && return
  command -v gh >/dev/null || return 1
  echo "direct download failed; trying the GitHub API"
  gh api -H "Accept: application/vnd.github.raw" "$2" > "$3"
}

# notices <how>: the GPL-3.0 notices for the core, which the app carries
# from resources/licenses; how says how bowel comes to run it.
notices() {
NOTICES="$ROOT/resources/licenses/mihomo"
mkdir -p "$NOTICES"
fetch_source "https://raw.githubusercontent.com/MetaCubeX/mihomo/$VERSION/LICENSE" \
  "repos/MetaCubeX/mihomo/contents/LICENSE?ref=$VERSION" "$NOTICES/LICENSE"
# The notices below and the app's About section say GPL-3.0, so a future
# version under other terms has to stop the build until they are updated.
if ! grep -q 'GNU GENERAL PUBLIC LICENSE' "$NOTICES/LICENSE" || ! grep -q 'Version 3' "$NOTICES/LICENSE"; then
  echo "mihomo $VERSION is not under GPL-3.0; update the notices in this script" >&2
  exit 1
fi
cat > "$NOTICES/SOURCE.txt" <<EOF
mihomo $VERSION
Copyright (C) the mihomo and Clash authors

This program is free software under the GNU General Public License, version 3.
See LICENSE in this folder. It comes with ABSOLUTELY NO WARRANTY.

$1

Source code for this version:
  https://github.com/MetaCubeX/mihomo/tree/$VERSION
A copy is attached to each bowel release:
  https://github.com/21stware/bowel/releases
EOF
}

# A release attaches the matching source, so it stays available from bowel.
source_copy() {
if [ -n "${MIHOMO_SOURCE_DIR:-}" ]; then
  mkdir -p "$MIHOMO_SOURCE_DIR"
  fetch_source "https://github.com/MetaCubeX/mihomo/archive/refs/tags/$VERSION.tar.gz" \
    "repos/MetaCubeX/mihomo/tarball/$VERSION" "$MIHOMO_SOURCE_DIR/mihomo-$VERSION-source.tar.gz"
fi
}

if [ "$OS" = android ]; then
  notices "bowel's Android app runs mihomo as a separate program, built from the
source below with these changes, which mobile/android/build.sh makes:
  - listener/sing_tun/server_android.go: buildAndroidRules does nothing,
    as apps may not read /data/system/packages.list; the VPN service
    leaves apps out instead;
  - tunnel/tunnel.go: with a package-name resolver, the resolver alone
    finds the app behind a connection, as Android 10 and later require;
  - owner_android.go, from mobile/android/owner, is added to its main
    package as that resolver.
bowel's source code, with build.sh and these files, is attached to each
bowel release."
  source_copy
  fetch_geo
  exit 0
fi
if [ "$OS" = ios ]; then
  notices "bowel's iOS app runs mihomo as a library in its VPN extension
(mobile/bridge/tunnel, mobile/ios/PacketTunnel), built unmodified from the
source below."
  source_copy
  fetch_geo
  exit 0
fi
mkdir -p "$DEST"

if [ "$OS-$ARCH" = windows-amd64 ]; then
  # The default amd64 build needs AVX2 (x86-64-v3): on older PCs the core
  # never starts and Bowel shows no core at all. v1
  # runs on any amd64 CPU, as on Intel Macs below.
  MIHOMO_VARIANT="${MIHOMO_VARIANT-v1}"
fi
if [ "$OS" = windows ]; then
  ASSET="mihomo-$OS-$ARCH${MIHOMO_VARIANT:+-$MIHOMO_VARIANT}-$VERSION.zip"; BIN="mihomo.exe"
else
  # MIHOMO_VARIANT picks a build for older CPUs: the Docker image takes
  # amd64's "v1", which runs on the Atoms and Celerons of many NAS boxes,
  # where the default build stops on an illegal instruction.
  ASSET="mihomo-$OS-$ARCH${MIHOMO_VARIANT:+-$MIHOMO_VARIANT}-$VERSION.gz"; BIN="mihomo"
fi
if [ "$OS" = darwin ]; then
  # The name a release build's codesign makes the core's identifier of
  # (dev.moho.app.core): macOS 27 shows the core who opens connections only
  # under an identifier with a dot. See core.BinName.
  BIN="dev.moho.app.core.bin"
  rm -f "$DEST/mihomo" # the name before; mygo would bundle it as well
fi
if [ "$OS-$ARCH" = darwin-amd64 ]; then
  # The default amd64 build needs AVX2 (x86-64-v3), which Rosetta does not
  # run and some Intel Macs that run macOS 12, like the 2013 Mac Pro, lack.
  MIHOMO_VARIANT="${MIHOMO_VARIANT-v1}"
  ASSET="mihomo-$OS-$ARCH${MIHOMO_VARIANT:+-$MIHOMO_VARIANT}-$VERSION.gz"
fi
TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
fetch MetaCubeX/mihomo "$VERSION" "$ASSET" "$TMP/$ASSET"
# Each step is on its own line so that set -e stops the script when one fails
# (a failure on the left of && does not).
if [ "$OS" = windows ]; then
  # unzip is often missing (WSL, slim containers); Python's zipfile does the same.
  if command -v unzip >/dev/null; then
    unzip -o -q "$TMP/$ASSET" -d "$TMP/x"
  elif command -v python3 >/dev/null; then
    python3 -I -m zipfile -e "$TMP/$ASSET" "$TMP/x"
  else
    echo "need unzip or python3 to extract $ASSET" >&2
    exit 1
  fi
  mv "$TMP"/x/*.exe "$DEST/$BIN"
else
  gunzip -c "$TMP/$ASSET" > "$DEST/$BIN"
  chmod +x "$DEST/$BIN"
fi
"$DEST/$BIN" -v 2>/dev/null || true
echo "installed $DEST/$BIN"

notices "bowel runs the unmodified official binary ($ASSET) as a separate program."
source_copy
fetch_geo
