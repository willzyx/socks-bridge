#!/usr/bin/env bash
# Builds the dist/socks-bridge.msi installer. Needs go, curl, jq, gpgv, python3, wixl, msitools and internet access.
set -euo pipefail
cd "$(dirname "$(realpath "$0")")"

TOR_VERSION=16.0.4
TOR_FILE=tor-expert-bundle-windows-x86_64-$TOR_VERSION.tar.gz
TOR_URL=https://dist.torproject.org/torbrowser/$TOR_VERSION/$TOR_FILE
# Tor Browser Developers (signing key), https://support.torproject.org/tbb/how-to-verify-signature/
TOR_KEY=EF6E286DDA85EA2A4BA7DE684E2C6E8793298290
WINRES=github.com/tc-hib/go-winres@v0.3.3
PAYLOAD=cmd/socks-bridge/payload

# The build should not get in the way of other work on this computer.
renice -n 19 $$ >/dev/null
export GOMAXPROCS=4 GOFLAGS=-p=4
mkdir -p cache dist/tor "$PAYLOAD"

# Year.month.minute of the month: Windows compares no more than three numbers when upgrading.
version_at() { # seconds since 1970
  local month day hour minute
  read -r month day hour minute < <(date -u -d "@$1" '+%y.%-m %-d %-H %-M')
  echo "$month.$((day * 1440 + hour * 60 + minute))"
}
V=$(version_at "$(date +%s)")
# Windows would install two builds with the same version side by side instead of upgrading.
[ "$V" != "$(cat dist/version 2>/dev/null)" ] || { echo "There already was a build this minute, try again in a minute" >&2; exit 1; }

# To antivirus programs every new exe is an unknown file, and Microsoft reviews a reported file, not a program.
# So the same code must give the same socks-bridge.exe, byte for byte: its version is the time of the last commit
# that changed the code, the compiler is always the same, and there are no bridges or commit hash inside.
CODE=(cmd/socks-bridge internal go.mod go.sum icon/icon.ico icon/icon-off.ico ':!*_test.go')
EXE_V=$V
changed=$(git log -1 --format=%ct -- "${CODE[@]}" 2>/dev/null) || true
if [ -n "$changed" ] && [ -z "$(git status --porcelain -- "${CODE[@]}")" ]; then EXE_V=$(version_at "$changed"); fi
GOTOOLCHAIN=$(sed -n 's/^toolchain //p' go.mod); export GOTOOLCHAIN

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
# The date lets the program tell which of its lists is newer.
{ date -u '+# %FT%TZ'; ./bridges.sh; } >dist/bridges-default.txt

echo "== Client key"
[ -f secrets/client.key ] || go run ./cmd/keygen -dir secrets
cp secrets/client.pub "$PAYLOAD/client.pub"
go run ./cmd/seal -dir secrets -keys >"$PAYLOAD/bridges.key"

echo "== Checks"
run() { # name, command...: the output is shown in full, and only on failure
  local name=$1 out; shift
  if out=$("$@" 2>&1); then echo "ok   $name"; else printf 'FAIL %s\n%s\n' "$name" "$out"; return 1; fi
}
pids=()
run "tests" env BRIDGES_FILE="$PWD/dist/bridges-default.txt" go test ./internal/... & pids+=($!)
run "vet for Linux" go vet ./internal/... ./cmd/keygen ./cmd/check ./cmd/seal & pids+=($!)
run "vet for Windows" env GOOS=windows GOARCH=amd64 go vet ./... & pids+=($!)
run "version info" go run "$WINRES" make --in cmd/socks-bridge/winres.json --arch amd64 --out cmd/socks-bridge/rsrc \
  --product-version "$EXE_V" --file-version "$EXE_V" & pids+=($!)
for pid in "${pids[@]}"; do wait "$pid" || failed=1; done
[ -z "${failed:-}" ] || exit 1

echo "== Building $V, the program is $EXE_V"
before=$(sha256sum dist/socks-bridge.exe 2>/dev/null) || true
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -buildvcs=false \
  -ldflags "-H=windowsgui -X main.version=$EXE_V" -o dist/socks-bridge.exe ./cmd/socks-bridge
installer/build.sh "$V" "$EXE_V"
echo "$V" >dist/version
if [ "$before" = "$(sha256sum dist/socks-bridge.exe)" ]; then
  echo "socks-bridge.exe is the same as in the previous build"
else
  echo "socks-bridge.exe is NEW, antivirus programs have not seen it yet"
fi
ls -l dist/socks-bridge.msi
sha256sum dist/socks-bridge.exe dist/socks-bridge.msi
