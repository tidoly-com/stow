package immich

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/tidoly-com/stow/internal/i18n"
	"github.com/tidoly-com/stow/internal/media/mediatest"
)

// Someone reading English sees no Korean on any page (stow #8, #9): a sentence left out of the language
// file, or one written in the code without t, shows up here with what is around it.
func TestPagesInEnglishHaveNoKorean(t *testing.T) {
	e := start(t, t.TempDir(), newKey(t))
	owner := e.browserLogin("owner@example.com", "owner")
	token := e.login("owner@example.com", "owner")
	e.upload(token, "a.jpg", mediatest.JPEG(mediatest.Camera.Bytes(), 40, 30))
	english := &http.Cookie{Name: i18n.Cookie, Value: "en"}
	hangul := regexp.MustCompile(`[가-힣]+`)
	for _, path := range []string{"/login", "/", "/?show=videos", "/?show=mine", "/?show=favorites", "/places", "/people", "/albums",
		"/trash", "/status", "/admin", "/links", "/help", "/me/password", "/licenses", "/start/screen", "/start/folders", "/start/auto",
		"/outside", "/welcome", "/phone", "/admin/folders"} {
		res, body := e.browse(path, owner, english)
		if res.StatusCode != 200 {
			t.Errorf("%s: %d", path, res.StatusCode)
			continue
		}
		body = strings.ReplaceAll(body, `lang="ko">한국어<`, "") // the language switch names Korean in Korean
		for _, line := range strings.Split(body, "\n") {
			if hangul.MatchString(line) {
				t.Errorf("%s: %.200s", path, strings.TrimSpace(line))
			}
		}
	}
	// the page scripts get their words too
	if res, body := e.browse("/i18n/en.js", owner); res.StatusCode != 200 || !strings.Contains(body, "Restored") {
		t.Errorf("script words: %d %.80s", res.StatusCode, body)
	}
}
