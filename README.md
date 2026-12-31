# Socks Bridge

Gives internet access through the Windows 10/11 computer it is installed on. The computer connects to the Tor network by itself and opens a SOCKS5 proxy on an onion address, so no port forwarding is needed. Only the owner of the client key can connect.

The program's windows and installer are in Russian. Button and window names below are given in translation.

## Building

```
sudo apt install wixl msitools   # once
./build.sh
```

The result is the `dist/socks-bridge.msi` installer. The script verifies the signature of the Tor bundle, fetches fresh bridges for Russia and runs the tests.

The installer is new every time, but `socks-bridge.exe` inside it changes only together with its code: the bridges are a separate file, and the version of the program is the time of the last commit that changed the code. So the version in the program's window may be older than the one in "Settings" → "Apps". At the end the script says whether the program has changed. Uncommitted changes in the code always give a new one.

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

## New bridges

Bridges get blocked over time. The program finds new ones itself: once a day, while there is a connection, it starts a second Tor for a few minutes, asks the Tor Project for fresh bridges for Russia through it and checks which of them respond from the home computer. The working connection is not touched. If it is lost, Tor is started anew after 5 minutes with all the bridges known by then: the fresh ones, the sent ones and the ones from the installer.

### Sending bridges yourself

This is the last resort, for when all the bridges got blocked at once and the program could not help itself:

```
./publish.sh            # fresh bridges for Russia, different every day
./publish.sh list.txt   # your own list, one bridge per line, for example from @GetBridgesBot in Telegram
```

The script puts the list into the `bridges` branch of this repository on GitHub, encrypted and signed with keys derived from `secrets/client.key`. The new list replaces the previous one. The programs ask for it only after 15 minutes without a connection, and then every 15 minutes. They download it directly, not through Tor, and ignore lists with a wrong signature or older than the one they already have.

Anyone who has the installer can decrypt the list, but cannot create one.

## On the Windows computer

| Path | What it is |
|---|---|
| `C:\Program Files\SocksBridge\` | the program, `tor.exe`, `lyrebird.exe` and `bridges-default.txt`, the bridges from the installer. An upgrade replaces them all |
| Start menu → "Socks Bridge" | program shortcut: a window with the status, amount of data transferred and address |
| icon next to the clock | in color when connected; a click opens the window. Starts at Windows sign-in |
| `C:\ProgramData\SocksBridge\status.json` | address, status, connection and traffic counters; readable by everyone |
| `C:\ProgramData\SocksBridge\private\` | address key, `torrc`, the `socks-bridge.log` log; available to the service and administrators |
| `C:\ProgramData\SocksBridge\private\bridges.txt` | optional: your own list of bridges, one per line. It replaces all the others, and the program does not look for new ones then. Restart the `SocksBridge` service after adding, replacing or removing it |
| `C:\ProgramData\SocksBridge\private\bridges-fresh.txt` | the bridges that the program has found itself |
| `C:\ProgramData\SocksBridge\private\bridges-sent.txt` | the last list sent with `publish.sh`, as it was downloaded |
| `C:\ProgramData\SocksBridge\private\settings.txt` | optional, only for testing: shorter delays and another address of the bridge list, see `internal/settings`. Read when the service starts |

## Limitations

- The program can find new bridges only while at least one of the old ones works. If all of them get blocked at once, only a list sent through GitHub helps, and only if GitHub opens on the home computer. Otherwise someone has to install a newer `socks-bridge.msi` there.
- TCP only. Calls and QUIC, if you need them, will not go through the home computer.
- If the home computer suddenly loses power or Tor on it crashes, an already connected client may keep trying the old route for several more minutes (over 10 with Snowflake). Restarting Tor on the client helps. On a normal shutdown, restart, sleep or upgrade the program warns the network in advance, and the client usually recovers by itself within 1–2 minutes (with Snowflake the warning does not always get through).
- The clock on the home computer must be correct. Otherwise obfs4 bridges do not work, and after the clock is moved back Tor servers may reject the address for up to a day.
- The home network is blocked by address. The program does not know the router's own external address, so if the router serves its settings page on the external address from inside the network, the owner of the key will be able to reach it.
