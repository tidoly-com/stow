package web

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/tidoly-com/stow/internal/backup"
	"github.com/tidoly-com/stow/internal/i18n"
	"github.com/tidoly-com/stow/internal/lan"
	"github.com/tidoly-com/stow/internal/store"
)

// The admin page's 백업 (stow issue #7): where the data is copied once a day, how the last copy went, and one
// at once. Choosing the place walks this machine's folders: at home only, as choosing where photos go is.

// backupLine is the last backup as the admin page says it.
type backupLine struct {
	When, Size, Problem string
	Copied              int
}

// adminBackup takes the place chosen — a folder, with a new one to make inside it — or, with off, none.
func (w *Web) adminBackup(rw http.ResponseWriter, r *http.Request, user store.User) {
	if !user.IsAdmin || w.Backup == nil {
		http.NotFound(rw, r)
		return
	}
	if r.FormValue("off") != "" {
		if err := w.Backup.SetPlace(r.Context(), ""); err != nil {
			w.fail(rw, err)
			return
		}
		http.Redirect(rw, r, "/admin", http.StatusSeeOther)
		return
	}
	if !lan.From(r) {
		w.adminPage(rw, r, user, awayFolders, http.StatusForbidden)
		return
	}
	dir := strings.TrimSpace(r.FormValue("path"))
	if name := strings.TrimSpace(r.FormValue("name")); name != "" && dir != "" {
		if strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
			w.adminPage(rw, r, user, i18n.T(r.Context(), "새 폴더 이름에는 / 와 \\ 를 쓸 수 없습니다: {0}", name), http.StatusBadRequest)
			return
		}
		dir = filepath.Join(dir, name)
	}
	switch err := w.Backup.SetPlace(r.Context(), dir); {
	case errors.Is(err, backup.ErrSameDisk):
		w.adminPage(rw, r, user, i18n.T(r.Context(), "데이터와 같은 디스크입니다 — 디스크가 고장 나면 백업도 같이 잃습니다. 다른 디스크(외장 디스크 · NAS)의 폴더를 골라 주세요: {0}", dir), http.StatusBadRequest)
	case err != nil:
		w.adminPage(rw, r, user, i18n.T(r.Context(), "이 폴더에는 백업할 수 없습니다. 전체 경로인지, 디스크가 연결되어 있고 쓸 수 있는지 확인해 주세요: {0}", dir), http.StatusBadRequest)
	default:
		http.Redirect(rw, r, "/admin#backup", http.StatusSeeOther)
	}
}

// adminBackupNow starts a backup at once.
func (w *Web) adminBackupNow(rw http.ResponseWriter, r *http.Request, user store.User) {
	if !user.IsAdmin || w.Backup == nil {
		http.NotFound(rw, r)
		return
	}
	w.Backup.Now()
	http.Redirect(rw, r, "/admin#backup", http.StatusSeeOther)
}
