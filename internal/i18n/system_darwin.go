package i18n

import (
	"os/exec"
	"strings"
)

// systemLanguages are the Mac's preferred languages, most wanted first. An app opened from the Finder has
// no LANG, so it asks the system.
func systemLanguages() []string {
	out, err := exec.Command("defaults", "read", "-g", "AppleLanguages").Output()
	if err != nil {
		return nil
	}
	var tags []string
	for _, f := range strings.FieldsFunc(string(out), func(r rune) bool { return strings.ContainsRune("(),\"\n\t ", r) }) {
		tags = append(tags, f)
	}
	return tags
}
