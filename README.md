# doppler-vpn

Linux client for the Doppler VPN. It connects to a Doppler server over
CONNECT-IP ([RFC 9484](https://www.rfc-editor.org/rfc/rfc9484)) on HTTP/3,
creates a TUN interface, and sends the machine's IPv4 traffic through the
server. The server forwards it to the internet with NAT and enforces the
Doppler ACL on every packet.

The server side (CONNECT-IP inside Doppler) is in the `doppler` repository.

## Status

Working end to end in the container test (see [Tests](#tests)). Limits:

- **IPv4 only.** IPv6 packets are dropped on both ends.
- **No DNS configuration.** The client keeps its own resolver. The DNS option of
  CONNECT-IP (draft-ietf-masque-connect-ip-dns) is not used yet.
- **Linux and Windows.** Linux needs `CAP_NET_ADMIN` (run as root, or grant the
  capability). Windows needs Administrator rights and is in testing; see
  [Windows](#windows).
- **Full tunnel, with bypass names.** Every IPv4 destination goes through the
  server, except the server's own address and the addresses of the names in
  *Bypass VPN* (below). Bypass works by address: a name is resolved when the
  tunnel starts and again every 5 minutes. Subdomains are not matched, so list
  each one (`www.example.com` is not covered by `example.com`). Browsers that
  resolve names themselves (DNS over HTTPS) can reach an address the list does
  not know, and that traffic goes through the tunnel.

## Requirements

- Go 1.26 or newer, to build.
- Linux with `/dev/net/tun` and `ip(8)`.
- A Doppler server with `connect_ip_pool` set (see the `doppler` README,
  section *CONNECT-IP*), and its certificate trusted by the client, or the
  system roots if the certificate is public.
- A user account on the server (`auth` users in its configuration).

## Build

```sh
go build -o doppler-vpn ./cmd/doppler-vpn
```

## Install from the apt repository

Packages are published to `https://packages.onnasoft.us` by the release
workflow (tags `v*`). Debian and Ubuntu, amd64:

```sh
sudo install -d -m 0755 /etc/apt/keyrings
sudo curl -fsSL -o /etc/apt/keyrings/onnasoft-archive-keyring.gpg \
  https://packages.onnasoft.us/onnasoft-archive-keyring.gpg
echo "deb [arch=amd64 signed-by=/etc/apt/keyrings/onnasoft-archive-keyring.gpg] https://packages.onnasoft.us stable main" \
  | sudo tee /etc/apt/sources.list.d/onnasoft.list
sudo apt update
sudo apt install doppler-vpn
```

The package installs `doppler-vpn-gui`, `doppler-vpnd` (the systemd service,
enabled on install), the `doppler-vpn` group and a desktop entry. To let a user
open the window, add them to the group, as described below.

To check the signing key before trusting it, compare its fingerprint with this
one, `AECE 1687 2A0C 5212 5662  5F0E E917 4063 C888 004E`:

```sh
gpg --show-keys /etc/apt/keyrings/onnasoft-archive-keyring.gpg
```

## Desktop app (GUI and service)

The desktop app has two parts:

- **`doppler-vpnd`**, a systemd service that runs as root. It creates the TUN
  device, changes the routes, and answers the window on a control socket at
  `/run/doppler-vpn/control.sock`. The socket belongs to the group `doppler-vpn`
  and is `0660`, so only its members can use it.
- **`doppler-vpn-gui`**, a window (Fyne) where you save servers, choose one,
  enter your password, and connect or disconnect. It runs as your user, not as
  root. The server URL can be only the host, for example
  `https://vpn.onnasoft.us`; the client adds the CONNECT-IP path. **New server**
  clears the fields to add another server while one is selected. Each saved
  server keeps a name, the URL and the user name in
  `~/.config/doppler-vpn/profiles.json` (mode `0600`). The password is never
  saved. The window opens with the server you used last. `-profiles <file>`
  uses another file.
- **Bypass VPN** is a list of names, one per line, that go directly and not
  through the server. It is saved in `~/.config/doppler-vpn/excluded-domains.txt`
  each time you press Connect. `-excluded <file>` uses another file. The
  command-line client (`doppler-vpn`) does not read this list.
- **System tray.** Where the desktop has a tray (KDE, XFCE, Cinnamon, and GNOME
  with the AppIndicator extension), the window has an icon that shows the state
  and a menu with *Show window*, *Disconnect* and *Quit*. Closing the window
  hides it and keeps the program running; the tunnel belongs to `doppler-vpnd`,
  so it is not affected either way. To quit, use *Quit* in the tray menu. On
  GNOME without the extension there is no tray icon: close the window only if
  you will run `pkill doppler-vpn-gui` to stop the program.
- **Notifications** appear when the connection starts, ends, or fails.

Members of `doppler-vpn` can connect and change the machine's network through
the service, so add only trusted users:

```sh
sudo usermod -aG doppler-vpn <user>     # takes effect at the next login
```

### Install (.deb)

```sh
packaging/deb/build.sh <version> <doppler-vpnd> <doppler-vpn-gui> <outdir>
sudo apt install ./doppler-vpn_<version>_amd64.deb
```

`doppler-vpnd` is built with `CGO_ENABLED=0`. `doppler-vpn-gui` needs cgo and the
GL and X11 headers (`libgl-dev`, `libx11-dev`, `libxcursor-dev`, `libxrandr-dev`,
`libxinerama-dev`, `libxi-dev`, `libxxf86vm-dev`, `libwayland-dev`,
`libxkbcommon-dev`, `libxkbcommon-x11-dev`), so it is built where they are
installed. The package adds the group and enables the service.

### Build the window in a container

The host does not need those headers if the window is built in a container:

```sh
docker run --rm -v "$PWD":/src:ro -v doppler-vpn-gomod:/go/pkg/mod \
  -v "$PWD/dist":/out golang:1.26-bookworm sh -c '... apt-get install ... ; \
  cd /src && go build -buildvcs=false -o /out/doppler-vpn-gui ./cmd/doppler-vpn-gui'
```

## Windows

The Windows client is in testing. It was run against `vpn.onnasoft.us` in a
Windows 11 virtual machine (VirtualBox), not on a physical machine.

### What is in place

- **`doppler-vpn.exe`**, the command-line client. It creates a Wintun adapter,
  sets its address, MTU 1280, DNS resolvers and routes (`0.0.0.0/1` and
  `128.0.0.0/1` through the tunnel, and a direct route to the server), and
  reverses them when it exits.
- **`doppler-vpnd.exe`**, the service `DopplerVPN` (runs as LocalSystem). It
  is installed with `doppler-vpnd.exe install` and removed with `remove`. It
  answers the window on the named pipe `\\.\pipe\doppler-vpn`. The pipe is open
  to SYSTEM, Administrators and interactive users; other accounts cannot connect.
  Its log is `%ProgramData%\doppler-vpn\doppler-vpnd.log`.
- **`doppler-vpn-gui.exe`**, the window. It connects, disconnects, shows the
  state and sends Windows notifications. It needs OpenGL: in a VM, enable 3D
  acceleration.
- **Installer** `packaging/windows/doppler-vpn.iss` (Inno Setup 7). It installs
  the three programs and `wintun.dll` to `Program Files\Doppler VPN`, registers
  and starts the service, and adds Start menu and optional desktop shortcuts and
  a sign-in option. An upgrade stops the service first. Uninstalling closes the
  window, stops and removes the service, and deletes the files.

Checked in the VM: connection through the installed service with a live
server, a tunnel that carries traffic (a page fetched through it), the window
connecting and disconnecting, a silent install, an upgrade over an existing
install, and a silent uninstall.

### Build

The Windows files are built on Linux. `wintun.dll` comes from
<https://www.wintun.net> (version 0.14.1 was used; its SHA-256 is
`e5da8447dc2c320edc0fc52fa01885c103de8c118481f683643cacc3220dafce`):

```sh
# The window needs cgo: use a Windows cross compiler, for example llvm-mingw.
CC=x86_64-w64-mingw32-clang CXX=x86_64-w64-mingw32-clang++ \
  packaging/windows/build.sh 0.2.0 wintun.dll wintun-LICENSE.txt dist
```

This writes `dist/stage`, with the programs and the Inno Setup script. On
Windows, with Inno Setup 6 or later installed, compile the installer there:

```bat
cd dist\stage
"C:\Program Files (x86)\Inno Setup 6\ISCC.exe" /DMyAppVersion=0.2.0 doppler-vpn.iss
```

The installer is written to `dist\stage\dist\doppler-vpn-setup-0.2.0.exe`.
`MyAppVersion` defaults to `0.0.0` if it is not passed.

### Known gaps

- **Not signed.** Windows SmartScreen warns about the installer until it is
  signed with a code-signing certificate.
- **`wintun.dll` must sit next to `doppler-vpnd.exe`.** The installer does this.
  Without it the service starts but refuses to connect, and the window shows
  the load error.
- **IPv4 packets with TTL 1 still reach the server.** The server drops them and
  logs each one (about 20 per connection, in bursts). They are probably link-local
  multicast from the VM (mDNS or LLMNR); not yet confirmed by destination address.
- **A forced stop can leave routes behind.** After `taskkill /F` the routes to
  the server and to bypass addresses stay, pointing at the old gateway. The
  next start of the service removes them (see the checklist). Until then, the
  tunnel routes are gone and traffic uses the default route.
- **No Windows release yet.** The workflow builds the Windows installer as an
  artifact (job `windows`, with a SHA-256 file), but nothing is published from
  it: there is no release, no update channel, and the installer is signed only
  when the signing secrets are set. The secrets are not set yet, so it is unsigned.

### Checklist

Done (checked in a Windows 11 VM, against `vpn.onnasoft.us`):

- [x] CLI connects and configures the Wintun adapter; routes are reversed on exit
- [x] Service `DopplerVPN` runs and answers on the named pipe
- [x] Route test on a real adapter passes (`DOPPLER_NETCFG_WINDOWS_TEST=1`)
- [x] Live connect and disconnect through the service
- [x] Window connects, disconnects and sends notifications
- [x] Installer: silent install, upgrade, uninstall

Pending, in order. Each item can be tested before the next:

- [x] **1. Bypass and DNS on Windows.** Checked in the VM with `example.com` in
      *Bypass VPN*: its routes are direct (`10.0.2.2`), and a download from it
      moved the adapter's byte counters by about 300 bytes, against about 7 KB
      for a download through the tunnel. The adapter's resolvers are
      `1.1.1.1` and `1.0.0.1`, and a query to `1.1.1.1` moved its counters.
      The counters show where traffic goes, not packet contents: a packet
      capture would confirm it.
- [x] **2. Clean up after a forced stop.** Checked in the VM: after
      `taskkill /F` during a session, the state file listed the server and bypass
      routes; after the service started again, without connecting, the file was
      gone and only the default route remained. Also checked by a unit test that
      simulates the stop (`TestRecoverAfterForcedStop`). The next connect also
      removes an identical route left over before it adds its own.
- [x] **3. IPv6 off on the adapter.** Checked in the VM: `Disable-NetAdapterBinding
      -ComponentID ms_tcpip6` runs from the service and leaves the binding off for
      the whole session. Before the change, a session logged 31 IPv6 drops in 15
      seconds; after it, none in 77 seconds. The client also drops non-IPv4
      packets before sending them, which covers the short window before the
      binding is off (`TestIsIPv4`).
- [x] **4. Tray icon** checked on a Windows taskbar, with the window closed.
      The icon appears in the notification area (disconnected state). Closing
      the window hides it and the process keeps running; *Show window* brings it
      back; *Quit* in the tray menu ends the process. The first icon update used
      to fail with "tray not ready yet" and is now made after the tray starts.
      Not yet seen: the connected-state icon, changed during a live session.
- [x] **5. Installer finished.** `build-installer.bat` passes the version from
      `build.sh` to Inno Setup. Checked in the VM with 0.2.1: silent install
      returns 0, the service is RUNNING, Apps shows 0.2.1, the Start menu has
      *Doppler VPN* and its uninstall shortcut, and the desktop has an icon.
      Silent uninstall returns 0, removes the service and the Start menu
      entries, and leaves no `Program Files\Doppler VPN` folder. Not a new
      machine: the VM had an earlier install, removed first, so a fresh Windows
      install is still untested.
- [ ] **6. Signing** of the installer and the programs, so SmartScreen stops
      warning. The mechanism is done and checked in the VM with a test
      certificate: `sign.ps1` signs the programs, and the installer and its
      uninstaller are signed through Inno Setup. Set `DOPPLER_SIGN_PFX` and
      `DOPPLER_SIGN_PASS` before `build-installer.bat`; without them the build is
      unsigned. Still missing: a real code-signing certificate, which is needed
      before SmartScreen stops warning. A self-signed certificate does not help.
- [ ] **7. Windows build in `release.yml`,** signed, with a SHA-256 file next to
      the installer. Done in the job `windows`: on GitHub it builds the installer
      and the SHA-256 file, and the checksum matches. Still open: the signing
      secrets (`WINDOWS_SIGN_PFX_BASE64`, `WINDOWS_SIGN_PASS`) are not set, so the
      installer is unsigned.
- [ ] **8. Client upgrades:** decide how users get new versions and test an
      upgrade from the previous release.

Tests that change the machine are off by default. `DOPPLER_NETCFG_WINDOWS_TEST=1`
runs the route test in `internal/netcfg`, which needs Administrator rights.
`DOPPLER_LIVE_URL`, `DOPPLER_LIVE_USER` and `DOPPLER_LIVE_PASSWORD` run the live
service test in `internal/ctl`, against a real server.

## Use

```sh
export DOPPLER_VPN_PASSWORD='...'        # read from the environment, not a flag
sudo -E ./doppler-vpn \
  -server https://vpn.example.com:443/.well-known/masque/ip/ \
  -user alice
```

- `-server` is the CONNECT-IP URI. Its host and port must match what the server
  uses as `public_host` and `connect_udp_addr`.
- `-ca` adds a PEM certificate to the trusted roots (for private or test
  certificates).
- `-tun` names the TUN interface (default `doppler-vpn0`).

On start the client connects, receives its address, and configures:

1. the TUN interface with the assigned address, then brings it up;
2. a host route to the server through the original gateway, so the tunnel's
   own traffic does not enter the tunnel;
3. `0.0.0.0/1` and `128.0.0.0/1` through the TUN interface, which together
   cover all IPv4 without replacing the default route.

Ctrl-C or SIGTERM stops the session and reverses those changes.

## Tests

### End to end (containers)

`test/e2e/run.sh` runs the real client and server in Docker containers with TUN
devices. A web target sits on a network the client cannot reach directly, so
its traffic has to use the tunnel.

```sh
sh test/e2e/run.sh            # needs Docker, Go and openssl
KEEP=1 sh test/e2e/run.sh     # leave the containers running to inspect them
```

It builds both binaries, starts the server (Doppler with NAT) and the client,
and checks:

1. the web target answers through the tunnel;
2. its request comes from the server's address on the web network (NAT), not
   from the tunnel address;
3. a private address that the ACL does not permit is refused;
4. the client's routes are restored after it stops.

The last run passed all five checks.

### Packet logic (`doppler` repository)

The server's CONNECT-IP handler is tested in the `doppler` repository
(`handler/connectip_test.go`) with a fake TUN device and the connect-ip-go
client. It covers address assignment, relaying in both directions, the ACL
dropping denied destinations (including vpn mode), and authentication.

## Design notes

- The server does the forwarding and the address pool. The client only moves
  packets and configures the interface.
- The TUN package is copied from the `doppler` module (`internal/tun`). Keep
  the two copies in step.
- Configuration uses `ip(8)` on Linux and `netsh` and `route.exe` on Windows
  (`internal/netcfg`). The route to the server comes from `ip route get` on
  Linux and from `GetBestRoute` on Windows. Every change is reversed on exit.
- The control channel is a Unix socket on Linux and a named pipe on Windows
  (`internal/ctl`). The request and response format is the same on both.
- The Windows TUN device uses the Wintun driver through `golang.org/x/sys/windows`,
  without extra dependencies (`internal/tun`).

## Roadmap

- DNS configuration from the server.
- IPv6.
- Reconnect after a network change.
- Packaging (a `.deb` and a systemd unit) once the protocol is stable.
- Windows: the checklist in [Checklist](#checklist).

## License

GNU General Public License v3.0. See [LICENSE](LICENSE).
