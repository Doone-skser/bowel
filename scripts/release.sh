#!/usr/bin/env bash
# Builds bowel for release: mygo builds the app and the disk image and signs
# them with the Developer ID in mygo.json; this script then notarizes the
# disk image and staples the ticket to it and to the app.
#
# mygo can notarize by itself (macos.notarize), but it runs
# `notarytool submit --wait --output-format json`, which dies with a bus
# error under Xcode 27's notarytool after the upload. The plain-text form
# works, so the notarizing happens here.
#
# Needs the notary credentials in the keychain once:
#   xcrun notarytool store-credentials notary --key <AuthKey_….p8> --key-id <id> --issuer <uuid>
# or, where there is no such keychain (GitHub Actions), the App Store Connect
# key in NOTARY_KEY (a path), NOTARY_KEY_ID and NOTARY_ISSUER.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
if [ -n "${NOTARY_KEY:-}" ]; then
	AUTH=(--key "$NOTARY_KEY" --key-id "$NOTARY_KEY_ID" --issuer "$NOTARY_ISSUER")
else
	AUTH=(--keychain-profile "${NOTARY_PROFILE:-notary}")
fi

# Pass one or more architectures (arm64, amd64) to build and notarize a subset,
# as CI does across parallel macOS runners; with no arguments, build both.
ARCHS=("$@")
if [ "${#ARCHS[@]}" -eq 0 ]; then
	ARCHS=(arm64 amd64)
fi
PLATFORMS=""
for ARCH in "${ARCHS[@]}"; do
	case "$ARCH" in
	arm64 | amd64) ;;
	*)
		echo "unsupported macOS architecture '$ARCH' (expected arm64 or amd64)" >&2
		exit 1
		;;
	esac
	PLATFORMS="${PLATFORMS:+$PLATFORMS,}darwin/$ARCH"
done

# Apple silicon and Intel each get their own app, disk image and update
# manifest (update-darwin-<arch>.json), so an installed copy keeps updating
# from the manifest of its own architecture.
t0="$(date +%s)"
go tool mygo build -platform "$PLATFORMS" -skip-notarize .
build_secs="$(( $(date +%s) - t0 ))"
echo "timing: macos build ($PLATFORMS) ${build_secs}s"

summary_rows="| mygo build (\`$PLATFORMS\`) | ${build_secs}s |"

LOG="$(mktemp)"; trap 'rm -f "$LOG"' EXIT
for ARCH in "${ARCHS[@]}"; do
	DIR="$ROOT/build/darwin-$ARCH"
	t_verify="$(date +%s)"
	# macOS 27 lets the core tell which program opened a connection only when
	# its signing identifier has a dot in it; codesign makes it of the file's
	# name (core.BinName). Rules by application depend on it, so a build where
	# it came out otherwise is not released.
	CORE="$DIR/bowel.app/Contents/Resources/bin/dev.moho.app.core.bin"
	CORE_ID="$(codesign -d -v "$CORE" 2>&1 | sed -n 's/^Identifier=//p')"
	if [ "$CORE_ID" != dev.moho.app.core ]; then
		echo "the core is signed as '$CORE_ID', not dev.moho.app.core: $CORE" >&2
		exit 1
	fi
	# EasyTier in the core is killed by macOS without this
	# (core.entitlements.plist).
	CORE_ENT="$(codesign -d --entitlements - "$CORE" 2>/dev/null)"
	if [[ "$CORE_ENT" != *com.apple.security.cs.allow-unsigned-executable-memory* ]]; then
		echo "the core is signed without its entitlement: $CORE" >&2
		exit 1
	fi
	# A core of the other architecture would leave the app with no proxy.
	CORE_ARCH="$(lipo -archs "$CORE")"
	WANT="$ARCH"; [ "$ARCH" = amd64 ] && WANT=x86_64
	if [ "$CORE_ARCH" != "$WANT" ]; then
		echo "the core of the $ARCH app is built for '$CORE_ARCH': $CORE" >&2
		exit 1
	fi
	verify_secs="$(( $(date +%s) - t_verify ))"

	DMG="$(ls -t "$DIR"/*-"$ARCH".dmg | head -1)"
	t_notary="$(date +%s)"
	xcrun notarytool submit "$DMG" "${AUTH[@]}" --wait >"$LOG" 2>&1 || true
	notary_secs="$(( $(date +%s) - t_notary ))"
	tr '\r' '\n' <"$LOG" | grep -v '^Current status' >&2
	if ! grep -q 'status: Accepted' "$LOG"; then
		echo "notarization was not accepted; see: xcrun notarytool log <id> ${AUTH[*]}" >&2
		exit 1
	fi

	t_staple="$(date +%s)"
	xcrun stapler staple "$DMG"
	xcrun stapler staple "$DIR/bowel.app"
	spctl -a -t open --context context:primary-signature "$DMG"
	staple_secs="$(( $(date +%s) - t_staple ))"

	echo "timing: macos $ARCH verify ${verify_secs}s, notarize ${notary_secs}s, staple+spctl ${staple_secs}s"
	echo "notarized: $DMG"
	summary_rows="$summary_rows
| verify core (\`$ARCH\`) | ${verify_secs}s |
| notarize (\`$ARCH\`) | ${notary_secs}s |
| staple + spctl (\`$ARCH\`) | ${staple_secs}s |"
done

total_secs="$(( $(date +%s) - t0 ))"
echo "timing: macos total ($PLATFORMS) ${total_secs}s"
if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
	{
		echo "### macOS build & notarize timing (\`$PLATFORMS\`)"
		echo ""
		echo "| Phase | Duration |"
		echo "|---|---:|"
		printf '%s\n' "$summary_rows"
		echo "| **Total** | **${total_secs}s** |"
		echo ""
	} >>"$GITHUB_STEP_SUMMARY"
fi
