// Command doppler-vpn-gui is the desktop window of the Doppler VPN client. It
// does not touch the network: it sends the settings to doppler-vpnd over the
// control socket. The URL and user name are remembered; the password is not.
package main

import (
	"flag"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/onnasoft/doppler-vpn/internal/ctl"
	"github.com/onnasoft/doppler-vpn/internal/session"
)

const (
	prefURL  = "server_url"
	prefUser = "user"
)

func main() {
	socket := flag.String("socket", "/run/doppler-vpn/control.sock", "control socket of doppler-vpnd")
	flag.Parse()

	a := app.NewWithID("com.onnasoft.dopplervpn")
	w := a.NewWindow("Doppler VPN")

	url := widget.NewEntry()
	url.SetPlaceHolder("https://vpn.example.com:443/.well-known/masque/ip/")
	url.SetText(a.Preferences().StringWithFallback(prefURL, ""))
	user := widget.NewEntry()
	user.SetText(a.Preferences().StringWithFallback(prefUser, ""))
	pass := widget.NewPasswordEntry()

	// Both labels are selectable, so the text of a message can be copied with the
	// mouse or with Ctrl+C. The copy button below copies the error in one click.
	state := widget.NewLabel("Disconnected")
	state.Selectable = true
	detail := widget.NewLabel("")
	detail.Selectable = true
	detail.Wrapping = fyne.TextWrapWord

	connect := widget.NewButton("Connect", nil)
	disconnect := widget.NewButton("Disconnect", nil)
	disconnect.Disable()
	copyError := widget.NewButton("Copy error", func() {
		w.Clipboard().SetContent(detail.Text)
	})

	var lastState session.State

	refresh := func(st session.Status) {
		lastState = st.State
		fyne.Do(func() {
			state.SetText(stateText(st))
			detail.SetText(st.Error)
			if st.State == session.Connected {
				connect.Disable()
				disconnect.Enable()
			} else if st.State == session.Disconnected {
				connect.Enable()
				disconnect.Disable()
			}
		})
	}

	connect.OnTapped = func() {
		if url.Text == "" || user.Text == "" || pass.Text == "" {
			dialog.ShowInformation("Missing data", "Enter the server URL, the user and the password.", w)
			return
		}
		a.Preferences().SetString(prefURL, url.Text)
		a.Preferences().SetString(prefUser, user.Text)
		connect.Disable()
		state.SetText("Connecting...")
		req := ctl.Request{Cmd: "connect", URL: url.Text, User: user.Text, Password: pass.Text}
		pass.SetText("")
		go func() {
			resp, err := ctl.Send(*socket, req)
			if err != nil {
				refresh(session.Status{State: session.Disconnected, Error: err.Error()})
				return
			}
			if !resp.OK {
				refresh(session.Status{State: session.Disconnected, Error: resp.Error})
				return
			}
			refresh(resp.Status)
		}()
	}

	disconnect.OnTapped = func() {
		disconnect.Disable()
		go func() {
			resp, err := ctl.Send(*socket, ctl.Request{Cmd: "disconnect"})
			if err != nil {
				refresh(session.Status{State: session.Disconnected, Error: err.Error()})
				return
			}
			refresh(resp.Status)
		}()
	}

	// Poll the service so the window follows a drop or a change made elsewhere.
	go func() {
		for range time.Tick(2 * time.Second) {
			resp, err := ctl.Send(*socket, ctl.Request{Cmd: "status"})
			if err != nil {
				refresh(session.Status{State: session.Disconnected, Error: err.Error()})
				continue
			}
			if resp.Status.State != lastState || resp.Status.Error != "" {
				refresh(resp.Status)
			}
		}
	}()

	form := widget.NewForm(
		widget.NewFormItem("Server URL", url),
		widget.NewFormItem("User", user),
		widget.NewFormItem("Password", pass),
	)
	w.SetContent(container.NewVBox(
		form,
		container.NewGridWithColumns(2, connect, disconnect),
		state,
		detail,
		copyError,
	))
	w.Resize(fyne.NewSize(520, 360))
	w.ShowAndRun()
}

func stateText(st session.Status) string {
	switch st.State {
	case session.Connected:
		return "Connected: " + st.Address
	case session.Connecting:
		return "Connecting..."
	case session.Disconnecting:
		return "Disconnecting..."
	default:
		return "Disconnected"
	}
}
