package i18n

import "golang.org/x/sys/windows"

// systemLanguages are the languages Windows shows its own screens in, most wanted first.
func systemLanguages() []string {
	tags, _ := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	return tags
}
