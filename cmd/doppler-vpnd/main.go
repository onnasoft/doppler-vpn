// Command doppler-vpnd is the privileged service of the Doppler VPN client. It
// runs as root, owns the TUN device and the routes, and answers the GUI or CLI
// on a control socket. Only members of the socket's group can connect.
package main

import (
	"flag"
	"log"
	"os"
	"os/signal"
	"os/user"
	"strconv"
	"syscall"

	"github.com/onnasoft/doppler-vpn/internal/ctl"
	"github.com/onnasoft/doppler-vpn/internal/session"
)

func main() {
	socket := flag.String("socket", "/run/doppler-vpn/control.sock", "control socket path")
	group := flag.String("group", "doppler-vpn", "group allowed to use the socket")
	tun := flag.String("tun", "doppler-vpn0", "TUN interface name")
	flag.Parse()

	if os.Geteuid() != 0 {
		log.Fatal("doppler-vpnd must run as root (it configures the network)")
	}
	gid, err := groupID(*group)
	if err != nil {
		log.Fatal(err)
	}

	m := session.New(session.LinuxDeps())
	l, err := ctl.Listen(*socket, gid)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("listening on %s (group %s)", *socket, *group)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		log.Print("stopping: restoring the network")
		if err := m.Disconnect(); err != nil {
			log.Printf("disconnect: %v", err)
		}
		l.Close()
	}()

	if err := ctl.NewServer(m, *tun).Serve(l); err != nil {
		log.Fatal(err)
	}
	os.Remove(*socket)
}

func groupID(name string) (int, error) {
	g, err := user.LookupGroup(name)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(g.Gid)
}
