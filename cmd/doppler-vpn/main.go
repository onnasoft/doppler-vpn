// Command doppler-vpn is the Linux client for the Doppler VPN. It is a stub:
// the tunnel (CONNECT-IP over HTTP/3, RFC 9484) is not implemented yet.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "doppler-vpn: not implemented yet")
	os.Exit(1)
}
