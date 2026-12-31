#!/usr/bin/env bash
# build.sh version exe-version: builds dist/socks-bridge.msi. Called from ../build.sh, needs wixl, msitools and python3.
set -euo pipefail
cd "$(dirname "$(realpath "$0")")/.."
msi=dist/socks-bridge.msi
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT

rm -f "$msi"
wixl -a x64 -D Version="$1" -o "$msi" installer/socks-bridge.wxs

# Windows rejects the archive made by wixl, see cab.py for details. Names and order match the File table.
installer/cab.py "$tmp/files.cab" Exe=dist/socks-bridge.exe TorExe=dist/tor/tor.exe LyrebirdExe=dist/tor/lyrebird.exe \
  BridgesTxt=dist/bridges-default.txt
msibuild "$msi" -a files.cab "$tmp/files.cab"

# The database must switch to UTF-8 before any Russian text is added.
printf '\r\n\r\n65001\t_ForceCodepage\r\n' >"$tmp/_ForceCodepage.idt"
msibuild "$msi" -i "$tmp/_ForceCodepage.idt"

# Without a version in the table, Windows would take the old exe for a newer one when upgrading and would not replace it.
queries=(-q "UPDATE \`File\` SET \`Version\`='$2.0', \`Language\`='1033' WHERE \`File\`='Exe'")
# Every query ends with ";" at the end of a line. Line breaks inside text must be CRLF in an MSI.
while IFS= read -r -d $'\x01' query; do
  query=${query#"${query%%[![:space:]]*}"}
  queries+=(-q "${query//$'\n'/$'\r\n'}")
done < <(cat installer/service.sql installer/dialogs.sql | grep -v '^-- ' | sed 's/;$/\x01/')
msibuild "$msi" "${queries[@]}"
