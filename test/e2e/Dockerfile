# Image for the Doppler VPN end-to-end test: the server, the client and the web
# target all use it. Binaries and certificates are copied in by run.sh.
FROM debian:12-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends iproute2 nftables python3 curl ca-certificates procps \
 && rm -rf /var/lib/apt/lists/*
