// Copyright (C) 2026 Julio Torres
//
// This file is part of Doppler VPN.
//
// Doppler VPN is free software: you can redistribute it and/or modify
// it under the terms of the GNU General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// Doppler VPN is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU General Public License for more details.
//
// You should have received a copy of the GNU General Public License
// along with Doppler VPN.  If not, see <https://www.gnu.org/licenses/>.

// Command doppler-vpn-gui is the desktop window of the Doppler VPN client. It
// does not touch the network: it sends the settings to doppler-vpnd over the
// control socket. The saved servers (name, URL and user name) are kept in a
// file in the user's configuration directory; the password is never saved.
package main

import (
	"flag"
	"log"
	"net/url"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/onnasoft/doppler-vpn/internal/ctl"
	"github.com/onnasoft/doppler-vpn/internal/domains"
	"github.com/onnasoft/doppler-vpn/internal/profiles"
	"github.com/onnasoft/doppler-vpn/internal/session"
)

// Preferences from the first version, which kept one server. They are moved
// into the profiles file once and then removed.
const (
	prefLegacyURL  = "server_url"
	prefLegacyUser = "user"
	prefLast       = "last_profile"
)

func main() {
	socket := flag.String("socket", ctl.DefaultSocket, "control socket (Linux) or named pipe (Windows) of doppler-vpnd")
	profilesFile := flag.String("profiles", "", "file with the saved servers (default: doppler-vpn/profiles.json in the user's configuration directory)")
	excludedFile := flag.String("excluded", "", "file with the domains that bypass the VPN (default: doppler-vpn/excluded-domains.txt in the user's configuration directory)")
	flag.Parse()

	path := *profilesFile
	if path == "" {
		var err error
		path, err = profiles.DefaultPath()
		if err != nil {
			log.Fatal(err)
		}
	}
	store := profiles.NewStore(path)

	excludedPath := *excludedFile
	if excludedPath == "" {
		var err error
		excludedPath, err = domains.DefaultPath()
		if err != nil {
			log.Fatal(err)
		}
	}
	excludedNames, excludedErr := domains.Load(excludedPath)

	a := app.NewWithID("com.onnasoft.dopplervpn")
	w := a.NewWindow("Doppler VPN")

	list, loadErr := store.Load()
	if loadErr == nil && len(list) == 0 {
		list = migrateLegacy(a, store)
	}

	// Both labels are selectable, so the text of a message can be copied with the
	// mouse or with Ctrl+C. The copy button below copies the error in one click.
	state := widget.NewLabel("Disconnected")
	state.Selectable = true
	detail := widget.NewLabel("")
	detail.Selectable = true
	detail.Wrapping = fyne.TextWrapWord
	if loadErr != nil {
		detail.SetText("Cannot read the saved servers: " + loadErr.Error())
	}
	if excludedErr != nil {
		detail.SetText("Cannot read the excluded domains: " + excludedErr.Error())
	}

	excluded := widget.NewMultiLineEntry()
	excluded.SetPlaceHolder("Names that go directly, not through the VPN, one per line.\nFor example: bank.example.com")
	excluded.SetText(strings.Join(excludedNames, "\n"))
	excluded.SetMinRowsVisible(4)

	server := widget.NewSelect(profiles.Names(list), nil)
	server.PlaceHolder = "Choose a saved server"
	nameEntry := widget.NewEntry()
	nameEntry.SetPlaceHolder("for example Home")
	urlEntry := widget.NewEntry()
	urlEntry.SetPlaceHolder("https://vpn.example.com:443/.well-known/masque/ip/")
	userEntry := widget.NewEntry()
	pass := widget.NewPasswordEntry()

	fill := func(p profiles.Profile) {
		nameEntry.SetText(p.Name)
		urlEntry.SetText(p.URL)
		userEntry.SetText(p.User)
	}

	// loading stops the selector's change handler from running when the window
	// itself changes the selection.
	loading := false
	selectProfile := func(name string) {
		loading = true
		server.SetOptions(profiles.Names(list))
		if name == "" {
			server.ClearSelected()
		} else {
			server.SetSelected(name)
		}
		loading = false
	}

	if last := a.Preferences().StringWithFallback(prefLast, ""); last != "" {
		if p, ok := profiles.Find(list, last); ok {
			selectProfile(p.Name)
			fill(p)
		}
	}

	server.OnChanged = func(name string) {
		if loading {
			return
		}
		if p, ok := profiles.Find(list, name); ok {
			fill(p)
			a.Preferences().SetString(prefLast, p.Name)
		}
	}

	connect := widget.NewButton("Connect", nil)
	disconnect := widget.NewButton("Disconnect", nil)
	disconnect.Disable()
	copyError := widget.NewButton("Copy error", func() {
		w.Clipboard().SetContent(detail.Text)
	})

	// New clears the selection and the fields, so a new server can be typed even
	// when another one is selected. Saved servers are not changed.
	newServer := widget.NewButton("New server", func() {
		selectProfile("")
		fill(profiles.Profile{})
		a.Preferences().RemoveValue(prefLast)
		detail.SetText("")
		w.Canvas().Focus(nameEntry)
	})

	save := widget.NewButton("Save server", func() {
		p := profiles.Profile{
			Name: strings.TrimSpace(nameEntry.Text),
			URL:  strings.TrimSpace(urlEntry.Text),
			User: strings.TrimSpace(userEntry.Text),
		}
		if err := profiles.Validate(p); err != nil {
			dialog.ShowInformation("Invalid server", err.Error(), w)
			return
		}
		next := profiles.Upsert(list, p)
		if err := store.Save(next); err != nil {
			dialog.ShowError(err, w)
			return
		}
		list = next
		a.Preferences().SetString(prefLast, p.Name)
		selectProfile(p.Name)
		detail.SetText("Saved " + p.Name + ".")
	})

	del := widget.NewButton("Delete server", func() {
		name := server.Selected
		if name == "" {
			dialog.ShowInformation("No server selected", "Choose a saved server to delete.", w)
			return
		}
		dialog.ShowConfirm("Delete server", "Delete "+name+" from the saved servers?", func(ok bool) {
			if !ok {
				return
			}
			next := profiles.Remove(list, name)
			if err := store.Save(next); err != nil {
				dialog.ShowError(err, w)
				return
			}
			list = next
			a.Preferences().RemoveValue(prefLast)
			selectProfile("")
			fill(profiles.Profile{})
			detail.SetText("Deleted " + name + ".")
		}, w)
	})

	var lastState session.State

	// tray is set when the desktop has a system tray (see below).
	var tray func(session.Status)

	refresh := func(st session.Status) {
		prev := lastState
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
			if tray != nil {
				tray(st)
			}
			notifyChange(a, prev, st)
		})
	}

	connect.OnTapped = func() {
		// The list is saved on every Connect, so what the window shows is what the
		// connection uses.
		names, err := domains.ParseText(excluded.Text)
		if err != nil {
			dialog.ShowInformation("Excluded domains", err.Error(), w)
			return
		}
		if err := domains.Save(excludedPath, names); err != nil {
			dialog.ShowError(err, w)
			return
		}
		if urlEntry.Text == "" || userEntry.Text == "" || pass.Text == "" {
			dialog.ShowInformation("Missing data", "Enter the server URL, the user and the password.", w)
			return
		}
		connect.Disable()
		state.SetText("Connecting...")
		req := ctl.Request{Cmd: "connect", URL: urlEntry.Text, User: userEntry.Text, Password: pass.Text, Exclude: names}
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
		widget.NewFormItem("Saved server", server),
		widget.NewFormItem("Name", nameEntry),
		widget.NewFormItem("Server URL", urlEntry),
		widget.NewFormItem("User", userEntry),
		widget.NewFormItem("Password", pass),
		widget.NewFormItem("Bypass VPN", excluded),
	)
	// On desktops with a system tray the window can be hidden, and the tray
	// shows the state and offers Disconnect and Quit. The tunnel belongs to
	// doppler-vpnd, so hiding or closing the window never changes it.
	if desk, ok := a.(desktop.App); ok {
		w.SetCloseIntercept(func() { w.Hide() })
		// The tray icon is set only when the state changes. Fyne applies the
		// first one itself, once the tray is ready (from the app icon); calling
		// SetSystemTrayIcon before that fails with "tray not ready yet".
		a.SetIcon(theme.CancelIcon())
		shown := session.Disconnected
		tray = func(st session.Status) {
			if st.State != shown {
				icon := theme.CancelIcon()
				if st.State == session.Connected {
					icon = theme.ConfirmIcon()
				}
				desk.SetSystemTrayIcon(icon)
				shown = st.State
			}
			status := fyne.NewMenuItem(stateText(st), nil)
			status.Disabled = true
			desk.SetSystemTrayMenu(fyne.NewMenu("Doppler VPN",
				status,
				fyne.NewMenuItemSeparator(),
				fyne.NewMenuItem("Show window", func() {
					w.Show()
					w.RequestFocus()
				}),
				&fyne.MenuItem{
					Label:    "Disconnect",
					Disabled: st.State != session.Connected,
					Action:   func() { disconnect.OnTapped() },
				},
				fyne.NewMenuItemSeparator(),
				fyne.NewMenuItem("Quit", func() { a.Quit() }),
			))
		}
		tray(session.Status{State: session.Disconnected})
	}

	w.SetContent(container.NewVBox(
		form,
		container.NewGridWithColumns(3, newServer, save, del),
		container.NewGridWithColumns(2, connect, disconnect),
		state,
		detail,
		copyError,
	))
	// The window is as tall as its content and cannot be resized or maximized.
	w.SetFixedSize(true)
	w.ShowAndRun()
}

// migrateLegacy turns the server remembered by the first version into a saved
// profile. It returns the resulting list and removes the old preferences.
func migrateLegacy(a fyne.App, store *profiles.Store) []profiles.Profile {
	prefs := a.Preferences()
	raw := prefs.StringWithFallback(prefLegacyURL, "")
	if raw == "" {
		return nil
	}
	p := profiles.Profile{Name: hostName(raw), URL: raw, User: prefs.StringWithFallback(prefLegacyUser, "")}
	prefs.RemoveValue(prefLegacyURL)
	prefs.RemoveValue(prefLegacyUser)
	if profiles.Validate(p) != nil {
		return nil
	}
	list := profiles.Upsert(nil, p)
	if err := store.Save(list); err != nil {
		log.Printf("saving migrated server: %v", err)
	}
	return list
}

func hostName(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "default"
	}
	return u.Hostname()
}

// notifyChange sends a system notification when the connection starts, ends or
// fails. Other updates (the same state, or the first status seen) stay quiet.
func notifyChange(a fyne.App, prev session.State, st session.Status) {
	msg := ""
	switch {
	case st.State == session.Connected && prev != session.Connected:
		msg = "Connected: " + st.Address
	case st.State == session.Disconnected && prev == session.Connected:
		msg = "Disconnected"
		if st.Error != "" {
			msg += ": " + st.Error
		}
	case st.State == session.Disconnected && prev == session.Connecting && st.Error != "":
		msg = "Connection failed: " + st.Error
	}
	if msg != "" {
		a.SendNotification(fyne.NewNotification("Doppler VPN", msg))
	}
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
