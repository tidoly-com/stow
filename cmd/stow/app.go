package main

import (
	"github.com/tidoly-com/stow/internal/i18n"
)

// app is what this build of the app is: tidoly stow's by default. A build of another program on the same
// ground (Plus, #47) puts its own in, in init, so that both can be on one PC and neither takes the other's
// port, settings, tray entry or login item.
var app = struct {
	Name     string // shown: the tray's tooltip, the window's title, messages, notifications, the login item
	Port     int    // stow's port everywhere (decided 2026-10-14)
	Dir      string // the settings' and the logs' folder, and the names a second start uses to reach the first
	Notifier string // the name Windows knows its notifications by
	Opening  string // the window's line until the server answers
	Running  string // the notification's line when the window is closed: what goes on in the tray
	QuitHint string // the menu's 끝내기, what it stops
	// Server is the server's arguments beside -listen, -public-url and -name, given the folder of the
	// server and its helpers. nil: stow's — the settings file the setup writes, and the photo helpers.
	Server func(bin string) []string
}{
	Name:     "tidoly stow",
	Port:     30891,
	Dir:      "tidoly-stow",
	Notifier: "tidoly.stow",
	Opening:  "사진 서버를 여는 중입니다…",
	Running:  "트레이에서 폰 사진을 받습니다. 끄려면 트레이 아이콘 → 끝내기.",
	QuitHint: "tidoly stow 를 끕니다 — 폰의 백업도 멈춥니다",
}

// tr puts s into this computer's language (stow #11): the app's words above are put in where they show.
func tr(s string, args ...any) string { return i18n.Tr(i18n.System(), s, args...) }
