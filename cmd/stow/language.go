package main

import (
	"log"
	"os"
	"path/filepath"
	"time"

	"fyne.io/systray"
	"github.com/tidoly-com/stow/internal/i18n"
)

// languageFile keeps the language chosen in the menu: "ko", "en", or nothing for this computer's. The
// installer and the uninstaller read it too.
func languageFile() string { return filepath.Join(settingsDir(), "language") }

// languageMenu is the menu's 언어 · Language: this computer's language, or one the program speaks. The
// choice goes for the menu, the messages and the window, which opens anew in it.
type languages struct {
	top     *systray.MenuItem
	choices map[string]*systray.MenuItem // "" is this computer's
	retitle func()                       // the rest of the menu, set by menu()
}

func languageMenu() *languages {
	l := &languages{top: systray.AddMenuItem("", ""), choices: map[string]*systray.MenuItem{}}
	l.choices[""] = l.top.AddSubMenuItem("", "")
	for _, lang := range i18n.Langs() {
		l.choices[lang] = l.top.AddSubMenuItem(languageName(lang), "")
	}
	l.show()
	for lang, item := range l.choices {
		go func() {
			for range item.ClickedCh {
				l.choose(lang)
			}
		}()
	}
	go l.watch()
	return l
}

// languageName is a language in itself, as a person who reads it looks for it.
func languageName(lang string) string {
	switch lang {
	case "ko":
		return "한국어"
	case "en":
		return "English"
	}
	return lang
}

func (l *languages) chosen() string {
	b, _ := os.ReadFile(languageFile())
	if lang := string(b); i18n.Known(lang) {
		return lang
	}
	return ""
}

// show writes the menu's own lines in the language now in use and ticks the one chosen.
func (l *languages) show() {
	l.top.SetTitle(tr("언어") + " · Language")
	l.choices[""].SetTitle(tr("이 PC 의 언어"))
	now := l.chosen()
	for lang, item := range l.choices {
		if lang == now {
			item.Check()
		} else {
			item.Uncheck()
		}
	}
}

// saveLanguage keeps a choice — "" or "auto" for this computer's — where the tray and the window read it.
func saveLanguage(lang string) error {
	if lang == "auto" {
		lang = ""
	}
	os.MkdirAll(settingsDir(), 0o755)
	if lang == "" {
		if err := os.Remove(languageFile()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if !i18n.Known(lang) {
		return os.ErrInvalid
	}
	return os.WriteFile(languageFile(), []byte(lang), 0o644)
}

func (l *languages) choose(lang string) {
	if err := saveLanguage(lang); err != nil {
		alert(err.Error())
		return
	}
	l.follow(lang)
	if windowOpen() {
		openWindowAt("/", true) // drawn again in the language just chosen
	}
}

// follow says the menu again in lang, chosen here or in the window's account menu.
func (l *languages) follow(lang string) {
	i18n.Choose(lang)
	log.Printf("language: %q chosen, now %s", lang, i18n.System())
	l.show()
	if l.retitle != nil {
		l.retitle()
	}
}

// watch follows choices made in the window, which is a process of its own and only writes the file.
func (l *languages) watch() {
	now := l.chosen()
	for range time.Tick(2 * time.Second) {
		if c := l.chosen(); c != now {
			now = c
			log.Printf("language: %q chosen in the window", c)
			l.follow(c)
		}
	}
}

// pageLanguage is what the window asks the pages for: the language chosen in the menu, or auto — the
// window's own, which is this computer's.
func pageLanguage() string {
	if b, _ := os.ReadFile(languageFile()); i18n.Known(string(b)) {
		return string(b)
	}
	return "auto"
}
