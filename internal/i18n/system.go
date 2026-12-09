package i18n

import (
	"os"
	"strings"
	"sync"
	"sync/atomic"
)

var system = sync.OnceValue(func() string {
	for _, tag := range systemLanguages() {
		return pick(tag)
	}
	for _, env := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} { // a terminal, or a system that says nothing else
		if v := os.Getenv(env); v != "" && v != "C" && v != "POSIX" {
			return pick(v)
		}
	}
	return Korean
})

// System is the language of this computer, for what has no browser to ask: the tray, the installer, the
// terminal. The rule is the browser's — a language the program speaks, else English — unless one was
// chosen in the tray's menu.
func System() string {
	if l, _ := chosen.Load().(string); Known(l) {
		return l
	}
	return system()
}

var chosen atomic.Value

// Choose makes System answer lang, as chosen in the tray's menu; "" goes back to the computer's.
func Choose(lang string) { chosen.Store(lang) }

// ChooseFrom reads what was chosen from file, as the tray keeps it; no file, or a language the program does
// not speak, is the computer's.
func ChooseFrom(file string) {
	b, _ := os.ReadFile(file)
	Choose(strings.TrimSpace(string(b)))
}

// pick turns "ko-KR", "ko_KR.UTF-8" or "en" into a language the program speaks.
func pick(tag string) string {
	primary := strings.ToLower(strings.FieldsFunc(tag, func(r rune) bool { return r == '-' || r == '_' || r == '.' })[0])
	if Known(primary) {
		return primary
	}
	return "en"
}
