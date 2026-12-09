package i18n

import (
	"os"
	"strings"
	"sync"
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
// terminal. The rule is the browser's — a language the program speaks, else English.
func System() string { return system() }

// pick turns "ko-KR", "ko_KR.UTF-8" or "en" into a language the program speaks.
func pick(tag string) string {
	primary := strings.ToLower(strings.FieldsFunc(tag, func(r rune) bool { return r == '-' || r == '_' || r == '.' })[0])
	if Known(primary) {
		return primary
	}
	return "en"
}
