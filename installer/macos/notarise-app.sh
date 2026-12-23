#!/bin/bash
# Codesign (Developer ID + hardened runtime), notarise and staple
# dist/DipDesk.app. Run after build-app.sh. Apple's notary service usually
# answers in 1–5 minutes.
#
# Environment:
#   NOTARY_PROFILE    keychain profile name; defaults to a reasonable choice
#                     for this Mac. Any `xcrun notarytool store-credentials`
#                     profile will work — pass one you already use.
#   CODESIGN_IDENTITY Developer ID Application identity string
#                     (default: the only one found on this Mac, if exactly one)
#
# One-time setup, if no profile is saved yet:
#   xcrun notarytool store-credentials <profile-name> \
#       --apple-id <your-apple-id-email> \
#       --team-id <your-team-id> \
#       --password <app-specific-password-from-appleid.apple.com>
# The team ID is on the certificate, in parentheses after your name in
#   `security find-identity -v -p codesigning`.

set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
APP="$ROOT/dist/DipDesk.app"
ENTITLEMENTS="$ROOT/installer/macos/entitlements.plist"
PROFILE="${NOTARY_PROFILE:-MSHV-NOTARY}"

if [ ! -d "$APP" ]; then
    echo "error: $APP not built — run installer/macos/build-app.sh first" >&2
    exit 1
fi

# Pick a signing identity. Prefer CODESIGN_IDENTITY; otherwise insist on
# exactly one Developer ID Application cert being installed, to avoid guessing.
if [ -z "${CODESIGN_IDENTITY:-}" ]; then
    mapfile -t ids < <(security find-identity -v -p codesigning | \
        awk -F'"' '/Developer ID Application/ {print $2}')
    if [ "${#ids[@]}" -eq 0 ]; then
        echo "error: no Developer ID Application cert in the keychain" >&2
        exit 1
    fi
    if [ "${#ids[@]}" -gt 1 ]; then
        echo "error: more than one Developer ID Application cert installed; set" >&2
        echo "  CODESIGN_IDENTITY=\"Developer ID Application: Your Name (TEAMID)\"" >&2
        printf '  installed:\n'
        printf '    %s\n' "${ids[@]}"
        exit 1
    fi
    CODESIGN_IDENTITY="${ids[0]}"
fi

echo "==> Signing $APP"
echo "    identity: $CODESIGN_IDENTITY"
codesign --force --timestamp --options runtime \
    --entitlements "$ENTITLEMENTS" \
    --sign "$CODESIGN_IDENTITY" \
    "$APP"
codesign --verify --strict --verbose=2 "$APP"

ZIP="$ROOT/dist/DipDesk-for-notary.zip"
rm -f "$ZIP"
ditto -c -k --keepParent "$APP" "$ZIP"

echo "==> Submitting to Apple notary ($PROFILE profile)"
if ! xcrun notarytool submit "$ZIP" --keychain-profile "$PROFILE" --wait 2>&1 | tee /tmp/dipdesk-notary.log; then
    rm -f "$ZIP"
    if grep -qi "No Keychain" /tmp/dipdesk-notary.log 2>/dev/null; then
        echo "" >&2
        echo "The keychain profile '$PROFILE' is not set up. One-time setup:" >&2
        echo "  xcrun notarytool store-credentials $PROFILE \\" >&2
        echo "      --apple-id <your-apple-id-email> \\" >&2
        echo "      --team-id <TEAM-ID-from-cert> \\" >&2
        echo "      --password <app-specific-password-from-appleid.apple.com>" >&2
    fi
    exit 1
fi
rm -f "$ZIP"

# Pull the submission id out of notarytool's output so we can fetch the log on
# failure. The "status:" line right before is the final verdict.
SUB_ID="$(awk '/^  id: / {id=$2} END {print id}' /tmp/dipdesk-notary.log)"
STATUS="$(awk '/^  status:/ {s=$2} END {print s}' /tmp/dipdesk-notary.log)"
if [ "$STATUS" != "Accepted" ]; then
    echo "error: notary returned status $STATUS" >&2
    if [ -n "$SUB_ID" ]; then
        echo "    fetching log for $SUB_ID…" >&2
        xcrun notarytool log "$SUB_ID" --keychain-profile "$PROFILE" >&2 || true
    fi
    exit 1
fi

echo "==> Stapling ticket"
xcrun stapler staple "$APP"
xcrun stapler validate "$APP"

echo "==> Gatekeeper check"
spctl --assess --type execute --verbose=2 "$APP"

echo ""
echo "done: $APP is Developer-ID signed, notarised and stapled."
