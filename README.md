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
- **Linux only**, and it needs `CAP_NET_ADMIN` (run as root, or grant the
  capability).
- **Full tunnel only.** Every IPv4 destination goes through the server, except
  the server's own address, which keeps a direct route.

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
- Configuration uses `ip(8)`. It is simple to audit, and every change is
  reversed on exit.

## Roadmap

- DNS configuration from the server.
- IPv6.
- Reconnect after a network change.
- Packaging (a `.deb` and a systemd unit) once the protocol is stable.
