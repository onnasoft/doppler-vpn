# doppler-vpn

Linux client for the Doppler VPN. It creates a TUN interface and carries IP
packets to a Doppler server over CONNECT-IP (RFC 9484) on HTTP/3.

Status: project skeleton. No tunnel is implemented yet.

The server side (CONNECT-IP inside Doppler) lives in the `doppler` repository.
