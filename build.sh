#!/usr/bin/env bash
# Builds the dist/socks-bridge.msi installer. Needs go, curl, jq, gpgv, python3, wixl, msitools and internet access.
set -euo pipefail
cd "$(dirname "$(realpath "$0")")"

TOR_VERSION=16.0.4
TOR_FILE=tor-expert-bundle-windows-x86_64-$TOR_VERSION.tar.gz
TOR_URL=https://dist.torproject.org/torbrowser/$TOR_VERSION/$TOR_FILE
# Tor Browser Developers (signing key), https://support.torproject.org/tbb/how-to-verify-signature/
TOR_KEY=EF6E286DDA85EA2A4BA7DE684E2C6E8793298290
BRIDGES_URL=https://bridges.torproject.org/moat/circumvention/settings
WINRES=github.com/tc-hib/go-winres@v0.3.3
PAYLOAD=cmd/socks-bridge/payload

# The build should not get in the way of other work on this computer.
renice -n 19 $$ >/dev/null
export GOMAXPROCS=4 GOFLAGS=-p=4
mkdir -p cache dist/tor "$PAYLOAD"

# Year.month.minute of the month: Windows compares no more than three numbers when upgrading.
V=$(date -u +%y.%-m).$(($(date -u +%-d) * 1440 + $(date -u +%-H) * 60 + $(date -u +%-M)))
# Windows would install two builds with the same version side by side instead of upgrading.
[ "$V" != "$(cat dist/version 2>/dev/null)" ] || { echo "There already was a build this minute, try again in a minute" >&2; exit 1; }

for tool in go curl jq gpgv python3 wixl msibuild; do
  command -v "$tool" >/dev/null || { echo "$tool not found. The installer is built with wixl and msitools: sudo apt install wixl msitools" >&2; exit 1; }
done

fetch() { curl -fsSL --retry 3 --max-time 600 -o "$2.part" "$1" && mv "$2.part" "$2"; }

echo "== Tor $TOR_VERSION"
[ -f "cache/$TOR_FILE" ] || fetch "$TOR_URL" "cache/$TOR_FILE"
[ -f "cache/$TOR_FILE.asc" ] || fetch "$TOR_URL.asc" "cache/$TOR_FILE.asc"
# The signature is checked on every build, and it must be made with this exact key.
signature=$(gpgv --status-fd 1 --keyring "$PWD/keys/torbrowser.gpg" "cache/$TOR_FILE.asc" "cache/$TOR_FILE" 2>/dev/null) ||
  { echo "Tor bundle signature mismatch, delete cache/ and try again" >&2; exit 1; }
grep -q "^\[GNUPG:\] VALIDSIG .* $TOR_KEY\$" <<<"$signature" || { echo "The Tor bundle is signed with a different key" >&2; exit 1; }
tar -xzf "cache/$TOR_FILE" -C dist/tor --strip-components=1 tor/tor.exe
tar -xzf "cache/$TOR_FILE" -C dist/tor --strip-components=2 tor/pluggable_transports/lyrebird.exe

echo "== Bridges for Russia"
curl -fsS --retry 3 --max-time 60 -H 'Content-Type: application/vnd.api+json' -d '{"country":"ru"}' "$BRIDGES_URL" |
  jq -er '.settings[].bridges.bridge_strings[]' >"$PAYLOAD/bridges.txt"

echo "== Client key"
[ -f secrets/client.key ] || go run ./cmd/keygen -dir secrets
cp secrets/client.pub "$PAYLOAD/client.pub"

echo "== Checks"
run() { # name, command...: the output is shown in full, and only on failure
  local name=$1 out; shift
  if out=$("$@" 2>&1); then echo "ok   $name"; else printf 'FAIL %s\n%s\n' "$name" "$out"; return 1; fi
}
pids=()
run "tests" env BRIDGES_FILE="$PWD/$PAYLOAD/bridges.txt" go test ./internal/... & pids+=($!)
run "vet for Linux" go vet ./internal/... ./cmd/keygen ./cmd/check & pids+=($!)
run "vet for Windows" env GOOS=windows GOARCH=amd64 go vet ./... & pids+=($!)
run "version info" go run "$WINRES" make --in cmd/socks-bridge/winres.json --arch amd64 --out cmd/socks-bridge/rsrc \
  --product-version "$V" --file-version "$V" & pids+=($!)
for pid in "${pids[@]}"; do wait "$pid" || failed=1; done
[ -z "${failed:-}" ] || exit 1

echo "== Building $V"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-H=windowsgui -X main.version=$V" \
  -o dist/socks-bridge.exe ./cmd/socks-bridge
installer/build.sh "$V"
echo "$V" >dist/version
ls -l dist/socks-bridge.msi
sha256sum dist/socks-bridge.msi
