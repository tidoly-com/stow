package i18n

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestBrowserLanguagePicksTheWords(t *testing.T) {
	for _, c := range []struct{ header, cookie, want string }{
		{"", "", Korean}, // an app or a script says nothing
		{"ko-KR,ko;q=0.9,en-US;q=0.8", "", Korean}, // a Korean browser
		{"en-US,en;q=0.9", "", "en"},
		{"id-ID,id;q=0.9", "", "en"},       // a language the program does not speak reads English
		{"fr;q=0.5, ko;q=0.8", "", Korean}, // the weights decide, not the order
		{"en-US", "ko", Korean},            // the account menu's choice wins
		{"ko", "en", "en"},
		{"ko", "xx", Korean}, // an unknown choice is no choice
	} {
		r := httptest.NewRequest("GET", "/", nil)
		if c.header != "" {
			r.Header.Set("Accept-Language", c.header)
		}
		if c.cookie != "" {
			r.Header.Set("Cookie", Cookie+"="+c.cookie)
		}
		if got := FromRequest(r); got != c.want {
			t.Errorf("%q %q: %s, want %s", c.header, c.cookie, got, c.want)
		}
	}
}

func TestSentencesTakeTheirArguments(t *testing.T) {
	catalog["test"] = map[string]entry{"{0}장": {One: "{0} photo", Other: "{0} photos"}, "{0} 의 {1}": {"{1} of {0}", "{1} of {0}"}}
	defer delete(catalog, "test")
	for _, c := range []struct {
		got, want string
	}{
		{Tr("test", "{0}장", 1), "1 photo"},
		{Tr("test", "{0}장", 3), "3 photos"},
		{Tr("test", "{0}장", "1"), "1 photo"},
		{Tr("test", "{0} 의 {1}", "a", "b"), "b of a"},
		{Tr("test", "없는 문장 {0}", 2), "없는 문장 2"}, // missing: the Korean, still filled in
		{Tr(Korean, "{0}장", 5), "5장"},
	} {
		if c.got != c.want {
			t.Errorf("%q, want %q", c.got, c.want)
		}
	}
}

// Every language file reads, and each sentence keeps the {n} of its Korean: a lost {1} would drop a number
// from the screen without anyone noticing.
func TestLanguageFilesKeepThePlaceholders(t *testing.T) {
	ph := regexp.MustCompile(`\{\d+\}`)
	files, _ := fs.Glob(locales, "locales/*/*.json")
	if len(files) == 0 {
		t.Fatal("no language files")
	}
	for _, f := range files {
		b, _ := locales.ReadFile(f)
		var words map[string]entry
		if err := json.Unmarshal(b, &words); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for k, v := range words {
			want := strings.Join(sorted(ph.FindAllString(k, -1)), " ")
			for _, form := range []string{v.One, v.Other} {
				if got := strings.Join(sorted(ph.FindAllString(form, -1)), " "); got != want {
					t.Errorf("%s: %q → %q: placeholders %q, want %q", f, k, form, got, want)
				}
				if form == "" {
					t.Errorf("%s: %q has an empty form", f, k)
				}
			}
		}
	}
}

func sorted(s []string) []string {
	for i := range s {
		for j := i + 1; j < len(s); j++ {
			if s[j] < s[i] {
				s[i], s[j] = s[j], s[i]
			}
		}
	}
	return s
}

// Every sentence in a language file is still in the code: one whose Korean was reworded would otherwise sit
// in the file forever while the screen shows the new Korean.
func TestLanguageFilesHoldOnlySentencesInUse(t *testing.T) {
	var code strings.Builder
	for _, root := range []string{"../../internal", "../../cmd"} {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || strings.HasSuffix(p, "_test.go") || strings.Contains(p, "/locales/") {
				return nil
			}
			switch filepath.Ext(p) {
			case ".go", ".html", ".js":
				b, _ := os.ReadFile(p)
				code.Write(b)
			}
			return nil
		})
	}
	all := code.String()
	if all == "" {
		t.Skip("the source is not here") // a test binary carried to another machine
	}
	for lang, words := range catalog {
		for k := range words {
			if !strings.Contains(all, k) && !strings.Contains(all, strings.NewReplacer(`"`, `\"`, `\`, `\\`, "\n", `\n`).Replace(k)) {
				t.Errorf("%s: no longer in the code: %q", lang, k)
			}
		}
	}
}

func TestSystemTagsBecomeLanguages(t *testing.T) {
	for tag, want := range map[string]string{"ko-KR": Korean, "ko_KR.UTF-8": Korean, "en-US": "en", "id-ID": "en", "en": "en"} {
		if got := pick(tag); got != want {
			t.Errorf("%s: %s, want %s", tag, got, want)
		}
	}
}

// A state made before anyone reads it goes into the reader's language, its parts too.
func TestTextIsPutIntoTheReadersLanguage(t *testing.T) {
	catalog["test"] = map[string]entry{"받지 못했습니다 — {0}": {"failed — {0}", "failed — {0}"}, "너무 많습니다": {"too many", "too many"}}
	defer delete(catalog, "test")
	err := Errorf("너무 많습니다")
	if got := Say("받지 못했습니다 — {0}", Of(err)).In("test"); got != "failed — too many" {
		t.Errorf("%q", got)
	}
	if got := Say("받지 못했습니다 — {0}", Of(errors.New("EOF"))).In("test"); got != "failed — EOF" {
		t.Errorf("%q", got)
	}
	if err.Error() != "너무 많습니다" {
		t.Errorf("an error reads Korean in the log: %q", err)
	}
	at := time.Date(2026, 10, 14, 15, 4, 0, 0, time.Local)
	if Moment(at).In(Korean) != "10월 14일 15:04" || Moment(at).In("en") != "Oct 14, 15:04" {
		t.Errorf("%s / %s", Moment(at).In(Korean), Moment(at).In("en"))
	}
}

// The tray opens the window with ?lang=: it is kept on the device, and the session cookie is left alone.
func TestLangInTheAddressIsKept(t *testing.T) {
	var got, session string
	h := Middleware(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		got = Lang(r.Context())
		if c, err := r.Cookie("stow_session"); err == nil {
			session = c.Value
		}
	}))
	for _, c := range []struct{ query, cookie, want, set string }{
		{"?lang=en", Cookie + "=ko; stow_session=s1", "en", "en"},
		{"?lang=auto", Cookie + "=en; stow_session=s1", Korean, ""},
		{"?lang=xx", Cookie + "=en; stow_session=s1", "en", "none"},
	} {
		r := httptest.NewRequest("GET", "/"+c.query, nil)
		r.Header.Set("Cookie", c.cookie)
		rw := httptest.NewRecorder()
		got, session = "", ""
		h.ServeHTTP(rw, r)
		set := "none"
		for _, k := range rw.Result().Cookies() {
			if k.Name == Cookie {
				set = k.Value
			}
		}
		if got != c.want || session != "s1" || set != c.set {
			t.Errorf("%s: %s (session %q), cookie set %q; want %s, %q", c.query, got, session, set, c.want, c.set)
		}
	}
}

func TestTheTraysChoiceWins(t *testing.T) {
	defer Choose("")
	Choose("en")
	if System() != "en" {
		t.Errorf("chosen English: %s", System())
	}
	Choose("xx")
	if System() != system() {
		t.Errorf("an unknown choice: %s", System())
	}
}
