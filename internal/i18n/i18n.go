// Package i18n puts the screens' words into the language of the person looking at them (#6, #8).
//
// The code is written in Korean, and a Korean sentence is its own key: T(ctx, "사진") gives "Photos" to
// someone reading English and "사진" to everyone else. Other languages live in locales/<lang>/*.json, one
// folder per language and one file per area of the program — a language is added by adding a folder. A
// sentence missing from a language's files shows in Korean.
//
// Values are plain strings, or {"one": …, "other": …} when the sentence counts something: the first argument
// picks the form. {0}, {1}, … stand for the arguments.
package i18n

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Korean is the language the code is written in.
const Korean = "ko"

//go:embed locales
var locales embed.FS

type entry struct {
	One, Other string
}

func (e *entry) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		e.One, e.Other = s, s
		return nil
	}
	var forms struct{ One, Other string }
	if err := json.Unmarshal(b, &forms); err != nil {
		return err
	}
	e.One, e.Other = forms.One, forms.Other
	return nil
}

// catalog holds, for each language, every sentence of every area; areas keeps which file a sentence came from,
// so a script can be given only its own area.
var (
	catalog = map[string]map[string]entry{}
	areas   = map[string]map[string]map[string]entry{}
)

func init() {
	langs, _ := fs.ReadDir(locales, "locales")
	for _, l := range langs {
		if !l.IsDir() {
			continue
		}
		lang := l.Name()
		catalog[lang], areas[lang] = map[string]entry{}, map[string]map[string]entry{}
		files, _ := fs.Glob(locales, "locales/"+lang+"/*.json")
		for _, f := range files {
			b, _ := locales.ReadFile(f)
			var words map[string]entry
			if err := json.Unmarshal(b, &words); err != nil {
				log.Fatalf("i18n: %s: %v", f, err) // a broken language file is a broken build; tests catch it first
			}
			area := strings.TrimSuffix(path.Base(f), ".json")
			areas[lang][area] = words
			for k, v := range words {
				catalog[lang][k] = v
			}
		}
	}
}

// Langs lists the languages the program speaks, Korean first.
func Langs() []string {
	out := []string{Korean}
	for l := range catalog {
		if l != Korean {
			out = append(out, l)
		}
	}
	sort.Strings(out[1:])
	return out
}

// Known says whether the program speaks lang.
func Known(lang string) bool { return lang == Korean || catalog[lang] != nil }

// Tr puts s into lang, with args in place of {0}, {1}, ….
func Tr(lang, s string, args ...any) string {
	if e, ok := catalog[lang][s]; ok {
		s = e.Other
		if len(args) > 0 && isOne(args[0]) {
			s = e.One
		}
	}
	if len(args) == 0 {
		return s
	}
	pairs := make([]string, 0, 2*len(args))
	for i, a := range args {
		if in, ok := a.(interface{ In(string) string }); ok { // a Text, a Moment: into lang too
			a = in.In(lang)
		}
		pairs = append(pairs, "{"+strconv.Itoa(i)+"}", fmt.Sprint(a))
	}
	return strings.NewReplacer(pairs...).Replace(s)
}

func isOne(a any) bool {
	switch n := a.(type) {
	case int:
		return n == 1
	case int64:
		return n == 1
	case string:
		return n == "1"
	}
	return false
}

type key struct{}

// With carries lang in ctx; T and Lang read it back.
func With(ctx context.Context, lang string) context.Context {
	return context.WithValue(ctx, key{}, lang)
}

// Lang is the language carried in ctx, Korean when none is.
func Lang(ctx context.Context) string {
	if l, ok := ctx.Value(key{}).(string); ok {
		return l
	}
	return Korean
}

// T puts s into the language carried in ctx.
func T(ctx context.Context, s string, args ...any) string { return Tr(Lang(ctx), s, args...) }

// Cookie is where a device keeps the language chosen in the account menu.
const Cookie = "stow_lang"

// FromRequest is the language to answer r in: the one chosen on this device, else the first of the browser's
// languages the program speaks, else English for a browser that asks for none of them (it does not read
// Korean). A request that says nothing — an app, a script — gets Korean.
func FromRequest(r *http.Request) string {
	if c, err := r.Cookie(Cookie); err == nil && Known(c.Value) {
		return c.Value
	}
	header := r.Header.Get("Accept-Language")
	if strings.TrimSpace(header) == "" {
		return Korean
	}
	type wanted struct {
		lang string
		q    float64
	}
	var list []wanted
	for _, part := range strings.Split(header, ",") {
		tag, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		q := 1.0
		if v, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				q = f
			}
		}
		primary, _, _ := strings.Cut(strings.ToLower(tag), "-")
		if primary != "" && primary != "*" && q > 0 {
			list = append(list, wanted{primary, q})
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].q > list[j].q })
	for _, w := range list {
		if Known(w.lang) {
			return w.lang
		}
	}
	if len(list) == 0 {
		return Korean
	}
	return "en"
}

// Middleware carries the language of each request in its context. A page asked for with ?lang=en keeps
// that language on the device, as the account menu does, and ?lang=auto forgets it — so the app's window
// opens in the language chosen in the tray.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Add("Vary", "Accept-Language, Cookie")
		if l := r.URL.Query().Get("lang"); l == "auto" || Known(l) {
			kept := r.Cookies() // the session and the rest stay; only the language is put anew
			r = r.Clone(r.Context())
			r.Header.Del("Cookie")
			for _, c := range kept {
				if c.Name != Cookie {
					r.AddCookie(c)
				}
			}
			if l == "auto" {
				http.SetCookie(rw, &http.Cookie{Name: Cookie, Path: "/", MaxAge: -1})
			} else {
				http.SetCookie(rw, &http.Cookie{Name: Cookie, Value: l, Path: "/", MaxAge: 365 * 24 * 3600, SameSite: http.SameSiteLaxMode})
				r.AddCookie(&http.Cookie{Name: Cookie, Value: l})
			}
		}
		next.ServeHTTP(rw, r.WithContext(With(r.Context(), FromRequest(r))))
	})
}

// Script is a script that defines t(s, …args) for the page's own scripts, with the sentences of the given
// areas in lang. It must load before them.
func Script(lang string, area ...string) []byte {
	words := map[string]entry{}
	for _, a := range area {
		for k, v := range areas[lang][a] {
			words[k] = v
		}
	}
	dict := map[string][2]string{}
	for k, v := range words {
		dict[k] = [2]string{v.One, v.Other}
	}
	b, _ := json.Marshal(dict)
	return []byte(`(function(){"use strict";const d=` + string(b) + `;` +
		`window.lang=` + strconv.Quote(lang) + `;` +
		`window.t=function(s,...a){const e=d[s];if(e)s=a.length&&(a[0]===1||a[0]==="1")?e[0]:e[1];` +
		`return s.replace(/\{(\d+)\}/g,(m,i)=>i<a.length?String(a[i]):m)};})();`)
}

var weekdaysKo = [...]string{"일", "월", "화", "수", "목", "금", "토"}

// Day writes a date as people of lang read it: "2026년 10월 14일 (수)" or "Wed, Oct 14, 2026".
func Day(lang string, at time.Time) string {
	if lang == Korean {
		return at.Format("2006년 1월 2일") + " (" + weekdaysKo[at.Weekday()] + ")"
	}
	return at.Format("Mon, Jan 2, 2006")
}

// Month writes a year and month: "2026년 10월" or "October 2026".
func Month(lang string, at time.Time) string {
	if lang == Korean {
		return at.Format("2006년 1월")
	}
	return at.Format("January 2006")
}

// Text is a sentence kept with what goes into it, for something made before anyone reads it — a state the
// admin page shows — and put into the reader's language then.
type Text struct {
	Key  string
	Args []any
}

// Say keeps a sentence for later.
func Say(key string, args ...any) Text { return Text{key, args} }

// In is the sentence in lang. An argument that is itself a Text, or a Moment, goes into lang too.
func (t Text) In(lang string) string { return Tr(lang, t.Key, t.Args...) }

// String is the sentence in Korean.
func (t Text) String() string { return t.In(Korean) }

// Moment is a time of this year as people of a language write it: "10월 14일 15:04" or "Oct 14, 15:04".
type Moment time.Time

func (m Moment) In(lang string) string {
	at := time.Time(m).Local()
	if lang == Korean {
		return at.Format("1월 2일 15:04")
	}
	return at.Format("Jan 2, 15:04")
}

// Error is an error whose words a reader may have in their own language.
type Error struct{ Text }

func (e *Error) Error() string { return e.Text.String() }

// Errorf makes an Error.
func Errorf(key string, args ...any) error { return &Error{Say(key, args...)} }

// Of is err's words for later: its Text when it has one, else its message as it is.
func Of(err error) any {
	var e *Error
	if errors.As(err, &e) {
		return e.Text
	}
	return err.Error()
}
