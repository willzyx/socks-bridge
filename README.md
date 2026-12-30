# Socks Bridge

Gives internet access through the Windows 10/11 computer it is installed on. The computer connects to the Tor network by itself and opens a SOCKS5 proxy on an onion address, so no port forwarding is needed. Only the owner of the client key can connect.

The program's windows and installer are in Russian. Button and window names below are given in translation.

## Building

```
sudo apt install wixl msitools   # once
./build.sh
```

The result is the `dist/socks-bridge.msi` installer. The script verifies the signature of the Tor bundle, fetches fresh bridges for Russia and runs the tests.

The first build creates the client key in `secrets/`. **Do not lose it:** its public part is embedded in every build, and without the private part there is no way to connect to the installed programs.

The program icon is built from `icon/*.svg` by `icon/build.sh`. Run it before building if you change the artwork.

The installer is described in `installer/`: `socks-bridge.wxs` (files, service, shortcut), `service.sql` (folder permissions, install and removal actions), `dialogs.sql` (windows and all the Russian text).

## Installation

Open `socks-bridge.msi`, read the text and click "Install". The program has no digital signature, so:

- for a downloaded file Windows shows the blue "Windows protected your PC" window: "More info" → "Run anyway";
- the permission prompt shows an unknown publisher.

After installation a window with the address opens, and the address is already copied. A newer `socks-bridge.msi` upgrades the program and keeps the address. To remove it: "Settings" → "Apps" → "Socks Bridge", which erases the address and all data.

Without windows, as administrator (`0` means success):

```
msiexec /i socks-bridge.msi /qn /norestart
msiexec /x socks-bridge.msi /qn /norestart
```

## Connecting

Key file for Tor (the `ClientOnionAuthDir` folder) or Orbot:

```
go run ./cmd/keygen -dir secrets -address ADDRESS.onion > home.auth_private
```

To check the connection while Tor is running with this key:

```
go run ./cmd/check -address ADDRESS.onion 192.168.1.1:80 127.0.0.1:445
```

The first line must show the home internet address, the second a different address (the Tor exit), and the listed hosts must be closed. `curl` will not do here: it does not support two SOCKS proxies in a row and silently bypasses the home computer.

## On the Windows computer

| Path | What it is |
|---|---|
| `C:\Program Files\SocksBridge\` | the program, `tor.exe`, `lyrebird.exe` |
| Start menu → "Socks Bridge" | program shortcut: a window with the status, amount of data transferred and address |
| icon next to the clock | in color when connected; a click opens the window. Starts at Windows sign-in |
| `C:\ProgramData\SocksBridge\status.json` | address, status, connection and traffic counters; readable by everyone |
| `C:\ProgramData\SocksBridge\private\` | address key, `torrc`, the `socks-bridge.log` log; available to the service and administrators |
| `C:\ProgramData\SocksBridge\private\bridges.txt` | optional: your own list of bridges instead of the embedded one, one per line. Restart the `SocksBridge` service after replacing it |

## Limitations

- TCP only. Calls and QUIC, if you need them, will not go through the home computer.
- If the home computer suddenly loses power or Tor on it crashes, an already connected client may keep trying the old route for several more minutes (over 10 with Snowflake). Restarting Tor on the client helps. On a normal shutdown, restart, sleep or upgrade the program warns the network in advance, and the client usually recovers by itself within 1–2 minutes (with Snowflake the warning does not always get through).
- The clock on the home computer must be correct. Otherwise obfs4 bridges do not work, and after the clock is moved back Tor servers may reject the address for up to a day.
- The home network is blocked by address. The program does not know the router's own external address, so if the router serves its settings page on the external address from inside the network, the owner of the key will be able to reach it.
