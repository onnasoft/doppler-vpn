#!/bin/sh
# Copyright (C) 2026 Julio Torres
#
# This file is part of Doppler VPN.
#
# Doppler VPN is free software: you can redistribute it and/or modify
# it under the terms of the GNU General Public License as published by
# the Free Software Foundation, either version 3 of the License, or
# (at your option) any later version.
#
# Doppler VPN is distributed in the hope that it will be useful,
# but WITHOUT ANY WARRANTY; without even the implied warranty of
# MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
# GNU General Public License for more details.
#
# You should have received a copy of the GNU General Public License
# along with Doppler VPN.  If not, see <https://www.gnu.org/licenses/>.

# End-to-end test of the Doppler VPN: a client container sends its IPv4 traffic
# through a TUN interface and CONNECT-IP to a server container, which forwards
# it (NAT) to a web container on another network. Needs Docker, Go, and the
# doppler source tree (DOPPLER_SRC, default: the sibling doppler directory).
#
#   1. the web target is reachable through the tunnel, and its request comes
#      from the server (NAT), not from the client's tunnel address
#   2. a private address the ACL does not permit is refused
#   3. stopping the client restores its routes
set -eu

HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
DOPPLER_SRC=${DOPPLER_SRC:-$ROOT/../doppler}
PREFIX=vpne2e
NET_CLIENT=$PREFIX-client
NET_WEB=$PREFIX-web
IMG=$PREFIX:latest
PASSWORD='Vpn-Test-2026!'
USER=tester
TMP=$(mktemp -d)
pass=0; fail=0

ok()   { pass=$((pass+1)); echo "PASS $1"; }
bad()  { fail=$((fail+1)); echo "FAIL $1"; }
cleanup() {
  if [ "${KEEP:-0}" = 1 ]; then echo "containers kept: $PREFIX-server $PREFIX-client $PREFIX-web"; return; fi
  docker rm -f $PREFIX-server $PREFIX-client $PREFIX-web >/dev/null 2>&1 || true
  docker network rm $NET_CLIENT $NET_WEB >/dev/null 2>&1 || true
  rm -rf "$TMP"
}
trap cleanup EXIT

# Leftovers of an earlier run (for example one kept with KEEP=1) would clash.
docker rm -f $PREFIX-server $PREFIX-client $PREFIX-web >/dev/null 2>&1 || true
docker network rm $NET_CLIENT $NET_WEB >/dev/null 2>&1 || true

echo "== build binaries"
(cd "$DOPPLER_SRC" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "$TMP/doppler" .)
(cd "$ROOT" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "$TMP/doppler-vpn" ./cmd/doppler-vpn)
HASH=$(cd "$DOPPLER_SRC" && printf '%s\n' "$PASSWORD" | go run ./cmd/hashpw)

echo "== certificate for the proxy name"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
  -keyout "$TMP/key.pem" -out "$TMP/cert.pem" -days 1 -subj /CN=server \
  -addext "subjectAltName=DNS:server" -addext "basicConstraints=critical,CA:FALSE" -addext "extendedKeyUsage=serverAuth" >/dev/null 2>&1

echo "== image and networks"
cp "$HERE/Dockerfile" "$TMP/"
docker build -q -t "$IMG" "$TMP" >/dev/null
docker network create $NET_CLIENT >/dev/null
docker network create $NET_WEB >/dev/null

echo "== containers"
docker run -d --name $PREFIX-web --network $NET_WEB "$IMG" \
  sh -c 'mkdir -p /srv && echo web-ok > /srv/index.html && exec python3 -m http.server 8000 --directory /srv' >/dev/null
docker run -d --name $PREFIX-server --network $NET_CLIENT --network-alias server --cap-add NET_ADMIN --device /dev/net/tun \
  --sysctl net.ipv4.ip_forward=1 "$IMG" sleep infinity >/dev/null
docker network connect $NET_WEB $PREFIX-server
docker run -d --name $PREFIX-client --network $NET_CLIENT --cap-add NET_ADMIN --device /dev/net/tun \
  "$IMG" sleep infinity >/dev/null

WEB_IP=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$NET_WEB\").IPAddress}}" $PREFIX-web)
SERVER_CLIENT_IP=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$NET_CLIENT\").IPAddress}}" $PREFIX-server)
SERVER_WEB_IP=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$NET_WEB\").IPAddress}}" $PREFIX-server)
echo "web $WEB_IP, server on the client network $SERVER_CLIENT_IP, on the web network $SERVER_WEB_IP"

echo "== server"
cat > "$TMP/config.yml" <<CONF
addr: "127.0.0.1:8000"
tls_addr: "127.0.0.1:8443"
tls_cert: /etc/doppler/cert.pem
tls_key: /etc/doppler/key.pem
public_host: server
connect_udp_addr: "0.0.0.0:443"
connect_ip_pool: "10.66.0.0/24"
tun_name: doppler0
logger: false
access_log: true
limit: 0
idle_timeout: 300
auth:
  enabled: true
  max_failures: 5
  users:
    $USER: '$HASH'
ACL:
  default: permit
  block_special_ranges: true
  permit:
    - "$WEB_IP"
CONF
docker exec $PREFIX-server mkdir -p /etc/doppler
docker cp "$TMP/doppler" $PREFIX-server:/usr/bin/doppler
docker cp "$TMP/config.yml" $PREFIX-server:/etc/doppler/config.yml
docker cp "$TMP/cert.pem" $PREFIX-server:/etc/doppler/cert.pem
docker cp "$TMP/key.pem" $PREFIX-server:/etc/doppler/key.pem
docker exec -d $PREFIX-server sh -c 'exec /usr/bin/doppler -c /etc/doppler/config.yml > /tmp/doppler.log 2>&1'
i=0
until docker exec $PREFIX-server ip link show doppler0 >/dev/null 2>&1 || [ $i -ge 20 ]; do
  sleep 1; i=$((i+1))
done
if ! docker exec $PREFIX-server ip link show doppler0 >/dev/null 2>&1; then
  bad "server created the TUN device"; docker exec $PREFIX-server cat /tmp/doppler.log || true
  echo "pass=$pass fail=$fail"; exit 1
fi
# The server's TUN address is the first of the pool. Traffic from the pool
# leaves through the network interfaces with NAT.
docker exec $PREFIX-server sh -c '
  ip addr add 10.66.0.1/24 dev doppler0 && ip link set doppler0 up &&
  nft add table ip nat && nft add chain ip nat post "{ type nat hook postrouting priority 100 ; }" &&
  nft add rule ip nat post ip saddr 10.66.0.0/24 masquerade'

echo "== client"
docker exec $PREFIX-client mkdir -p /etc/doppler
docker cp "$TMP/doppler-vpn" $PREFIX-client:/usr/bin/doppler-vpn
docker cp "$TMP/cert.pem" $PREFIX-client:/etc/doppler/ca.pem
docker exec -d -e DOPPLER_VPN_PASSWORD="$PASSWORD" $PREFIX-client sh -c \
  "exec doppler-vpn -server https://server:443/.well-known/masque/ip/ -user $USER -ca /etc/doppler/ca.pem > /tmp/client.log 2>&1"
i=0
until docker exec $PREFIX-client grep -q "connected:" /tmp/client.log 2>/dev/null || [ $i -ge 30 ]; do
  sleep 1; i=$((i+1))
done
if docker exec $PREFIX-client grep -q "connected:" /tmp/client.log; then
  ok "client connected and received an address"
else
  bad "client connected"; docker exec $PREFIX-client cat /tmp/client.log || true
  docker exec $PREFIX-server cat /tmp/doppler.log || true
  echo "pass=$pass fail=$fail"; exit 1
fi

echo "== tunnel checks"
body=$(docker exec $PREFIX-client curl -s --max-time 15 "http://$WEB_IP:8000/" || true)
if [ "$body" = "web-ok" ]; then ok "web target reached through the tunnel"; else bad "web target through the tunnel (got: $body)"; fi

# The web log's first field is the address the request came from: the server's
# address on the web network, because the server translates the tunnel traffic.
src=$(docker logs $PREFIX-web 2>&1 | grep 'GET / ' | tail -1 | awk '{print $1}')
if [ "$src" = "$SERVER_WEB_IP" ]; then
  ok "request came from the server (NAT), not the tunnel address"
else
  bad "NAT: target saw $src, want $SERVER_WEB_IP"
fi

if docker exec $PREFIX-client curl -s --max-time 5 "http://$SERVER_CLIENT_IP:8000/" >/dev/null 2>&1; then
  bad "a private address that is not permitted was reached"
else
  ok "a private address that is not permitted is refused"
fi

echo "== restore"
docker exec $PREFIX-client sh -c 'kill -INT $(pidof doppler-vpn)' || true
sleep 3
if docker exec $PREFIX-client ip -4 route | grep -q "0.0.0.0/1 \|128.0.0.0/1"; then
  bad "routes restored after stop"
else
  ok "routes restored after stop"
fi

echo "pass=$pass fail=$fail"
[ "$fail" -eq 0 ]
