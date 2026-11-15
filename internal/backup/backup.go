// Package backup copies the data to a place the customer chose — another disk, a NAS folder — as one set
// that a new install can be pointed at (stow issue #7). The customer chooses where; with none chosen there is
// no backup, and the place's soundness is the place's: decided before, built here.
//
// Files go over when their size or time differ, so only the first copy is long. A file gone from the data is
// not taken out of the backup at once: it is moved into .stow-backup/지움/<day>/ and kept there for a while,
// so that one deleted by mistake can still be had. The databases are not copied as files — they may be
// written to meanwhile — but taken whole with VACUUM INTO, each a sound copy of one moment. What is made
// again by itself (small pictures, downloaded models and helpers, temporary files, logs) is left out.
package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Meta is the backup's own folder inside the place, never copied from the data.
const Meta = ".stow-backup"

// gone is where files gone from the data wait, a folder a day.
const gone = "지움"

// Job is one backup: the data folder to the place, and what to leave out.
type Job struct {
	Data   string // the data folder: what is in it, and its .stow/ with the databases
	To     string // the place chosen
	Hidden string // the hidden folder's name inside the data: its *.db are taken whole
	// Skip names what is made again by itself, as paths under the data folder ("/" between parts): a
	// folder leaves out all in it; a name starting with "*." leaves out the files ending so anywhere
	Skip []string
	Keep time.Duration // how long a file gone from the data stays in the backup; 0: 30 days
	Now  func() time.Time
}

// Report is how a backup went.
type Report struct {
	At      time.Time `json:"at"`
	Took    string    `json:"took"`
	Copied  int       `json:"copied"`  // files copied, new or changed
	Same    int       `json:"same"`    // files already there
	Gone    int       `json:"gone"`    // files gone from the data, moved aside in the backup
	Bytes   int64     `json:"bytes"`   // the size of the data copied, all of it
	DBs     int       `json:"dbs"`     // databases taken whole
	Problem string    `json:"problem"` // what went wrong; "" when it went through
}

// ErrSameDisk: the place is on the disk the data is on — a disk that fails takes both.
var ErrSameDisk = errors.New("the backup is on the same disk as the data")

func (j Job) skipped(rel string, dir bool) bool {
	rel = filepath.ToSlash(rel)
	if rel == Meta || strings.HasPrefix(rel, Meta+"/") {
		return true
	}
	for _, s := range j.Skip {
		if strings.HasPrefix(s, "*.") {
			if !dir && strings.HasSuffix(rel, s[1:]) {
				return true
			}
			continue
		}
		if rel == s || strings.HasPrefix(rel, s+"/") {
			return true
		}
	}
	return false
}

// isDB tells the databases apart, and the files that go with them while they are open.
func (j Job) isDB(rel string) bool {
	rel = filepath.ToSlash(rel)
	dir, name := filepath.Dir(rel), filepath.Base(rel)
	if filepath.ToSlash(dir) != j.Hidden {
		return false
	}
	for _, end := range []string{".db", ".db-wal", ".db-shm", ".db-journal"} {
		if strings.HasSuffix(name, end) {
			return true
		}
	}
	return false
}

// Run makes the backup.
func Run(ctx context.Context, j Job) (Report, error) {
	now := time.Now
	if j.Now != nil {
		now = j.Now
	}
	r := Report{At: now()}
	start := time.Now()
	err := run(ctx, j, &r, now())
	r.Took = time.Since(start).Round(time.Second).String()
	if err != nil {
		r.Problem = err.Error()
	}
	return r, err
}

func run(ctx context.Context, j Job, r *Report, now time.Time) error {
	if j.Data == "" || j.To == "" {
		return errors.New("no data folder or no place")
	}
	if err := os.MkdirAll(j.To, 0o755); err != nil {
		return err
	}
	data, _ := filepath.Abs(j.Data)
	to, _ := filepath.Abs(j.To)
	if rel, err := filepath.Rel(data, to); err == nil && !strings.HasPrefix(rel, "..") {
		return errors.New("the backup is inside the data folder")
	}
	// the files: each one there in the data, copied when its size or time differ
	seen := map[string]bool{}
	err := filepath.WalkDir(data, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, _ := filepath.Rel(data, p)
		if rel == "." {
			return nil
		}
		if j.skipped(rel, d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() || j.isDB(rel) {
			return nil
		}
		seen[filepath.ToSlash(rel)] = true
		info, err := d.Info()
		if err != nil {
			return nil // gone meanwhile
		}
		r.Bytes += info.Size()
		dst := filepath.Join(to, rel)
		// within two seconds: a NAS or an exFAT disk keeps times coarser than the data's disk
		if was, err := os.Stat(dst); err == nil && was.Size() == info.Size() && was.ModTime().Sub(info.ModTime()).Abs() < 2*time.Second {
			r.Same++
			return nil
		}
		if err := copyFile(p, dst, info); err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		r.Copied++
		return nil
	})
	if err != nil {
		return err
	}
	// the databases, each taken whole
	if j.Hidden != "" {
		entries, _ := os.ReadDir(filepath.Join(data, j.Hidden))
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".db") {
				continue
			}
			rel := filepath.Join(j.Hidden, e.Name())
			if err := snapshot(ctx, filepath.Join(data, rel), filepath.Join(to, rel)); err != nil {
				return fmt.Errorf("%s: %w", rel, err)
			}
			seen[filepath.ToSlash(rel)] = true
			r.DBs++
		}
	}
	// what is in the backup and no longer in the data: aside, kept for a while
	day := now.Format("2006-01-02")
	err = filepath.WalkDir(to, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(to, p)
		if rel == "." {
			return nil
		}
		if filepath.ToSlash(rel) == Meta {
			return filepath.SkipDir
		}
		if d.IsDir() || seen[filepath.ToSlash(rel)] || j.skipped(rel, false) {
			return nil
		}
		aside := filepath.Join(to, Meta, gone, day, rel)
		if err := os.MkdirAll(filepath.Dir(aside), 0o755); err != nil {
			return err
		}
		if err := os.Rename(p, aside); err != nil {
			return err
		}
		r.Gone++
		return nil
	})
	if err != nil {
		return err
	}
	removeEmpty(to)
	return purge(filepath.Join(to, Meta, gone), now, j.Keep)
}

// copyFile copies a file through a temporary one beside it, then gives it the source's time — what the next
// backup compares.
func copyFile(src, dst string, info fs.FileInfo) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".stow-backup-part"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Chtimes(dst, info.ModTime(), info.ModTime())
}

// snapshot takes a database whole, as it is at one moment, while it may be written to.
func snapshot(ctx context.Context, src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", "file:"+src+"?_pragma=busy_timeout(60000)")
	if err != nil {
		return err
	}
	defer db.Close()
	tmp := dst + ".stow-backup-part"
	os.Remove(tmp)
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	for _, end := range []string{"-wal", "-shm"} { // the copy is whole: no log beside it
		os.Remove(dst + end)
	}
	return os.Rename(tmp, dst)
}

// removeEmpty takes out the folders left empty in the backup by files moved aside.
func removeEmpty(root string) {
	var dirs []string
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && p != root {
			if filepath.Base(p) == Meta && filepath.Dir(p) == root {
				return filepath.SkipDir
			}
			dirs = append(dirs, p)
		}
		return nil
	})
	sort.Slice(dirs, func(i, k int) bool { return len(dirs[i]) > len(dirs[k]) }) // the deepest first
	for _, d := range dirs {
		os.Remove(d) // only an empty one goes
	}
}

// purge takes out the days of files moved aside longer ago than keep.
func purge(dir string, now time.Time, keep time.Duration) error {
	if keep <= 0 {
		keep = 30 * 24 * time.Hour
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		t, err := time.ParseInLocation("2006-01-02", e.Name(), now.Location())
		if err != nil || !e.IsDir() {
			continue
		}
		if now.Sub(t) > keep {
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}
