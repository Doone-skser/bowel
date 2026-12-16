#!/usr/bin/env bash
# Sync the DIY branch with upstream, then test, build, push and install it.
# Use --no-install to leave the installed app untouched.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

INSTALL=1
if [ "${1:-}" = "--no-install" ]; then
  INSTALL=0
  shift
fi
if [ "$#" -ne 0 ]; then
  echo "usage: $0 [--no-install]" >&2
  exit 2
fi
if [ "$(uname -s)" != Darwin ]; then
  echo "this script installs the macOS app; run it on your Mac" >&2
  exit 1
fi
if [ "$(git branch --show-current)" != diy-main ]; then
  echo "switch to diy-main first" >&2
  exit 1
fi
if [ -n "$(git status --porcelain)" ]; then
  echo "commit or stash your changes first" >&2
  git status --short
  exit 1
fi

if command -v go >/dev/null 2>&1; then
  GO="$(command -v go)"
elif [ -x "$ROOT/../.bowel-go/bin/go" ]; then
  GO="$ROOT/../.bowel-go/bin/go"
else
  echo "Go 1.27.3 or later is required: https://go.dev/dl/" >&2
  exit 1
fi
export PATH="$(dirname "$GO"):$PATH"

git remote get-url upstream >/dev/null 2>&1 || \
  git remote add upstream https://github.com/21stware/bowel.git
echo "==> Fetching upstream"
git fetch upstream main
if git merge-base --is-ancestor upstream/main HEAD; then
  echo "diy-main already contains the latest upstream/main"
  exit 0
fi

echo "==> Merging upstream/main"
git merge --no-edit upstream/main

echo "==> Fetching the matching mihomo core"
./scripts/fetch-core.sh

echo "==> Running all tests"
CGO_ENABLED=0 "$GO" test ./...

ARCH="$("$GO" env GOARCH)"
echo "==> Building darwin/$ARCH"
"$GO" tool mygo build -platform "darwin/$ARCH" -sign - -skip-dmg

echo "==> Pushing diy-main"
git push origin HEAD:diy-main

if [ "$INSTALL" -eq 0 ]; then
  echo "Built $ROOT/build/darwin-$ARCH/bowel.app"
  exit 0
fi

APP=/Applications/bowel.app
BUILT="$ROOT/build/darwin-$ARCH/bowel.app"
[ -d "$BUILT" ] || { echo "built app is missing: $BUILT" >&2; exit 1; }
codesign --verify --deep --strict "$BUILT"

if [ -d "$APP" ]; then
  BACKUP_DIR="$HOME/Library/Application Support/bowel/backups"
  mkdir -p "$BACKUP_DIR"
  BACKUP="$BACKUP_DIR/bowel-app-before-diy-$(date +%Y%m%d-%H%M%S).app"
  cp -R "$APP" "$BACKUP"
  echo "Backed up the installed app to $BACKUP"
fi
if pgrep -x bowel >/dev/null 2>&1; then
  "$APP/Contents/MacOS/bowel" stop --json
  for _ in {1..50}; do
    pgrep -x bowel >/dev/null 2>&1 || break
    sleep 0.2
  done
fi
if pgrep -x bowel >/dev/null 2>&1; then
  echo "Bowel is still running; stop it before installing" >&2
  exit 1
fi

echo "==> Installing and restarting Bowel"
rsync -a --delete "$BUILT/" "$APP/"
codesign --verify --deep --strict "$APP"
open "$APP"
for _ in {1..30}; do
  "$APP/Contents/MacOS/bowel" health --json >/dev/null 2>&1 && break
  sleep 1
done
"$APP/Contents/MacOS/bowel" health --json
echo "DIY update installed: $(git rev-parse --short HEAD)"
