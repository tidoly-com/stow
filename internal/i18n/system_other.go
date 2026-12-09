//go:build !darwin && !windows

package i18n

// systemLanguages: on other systems the environment (LANG and its kind) says it.
func systemLanguages() []string { return nil }
