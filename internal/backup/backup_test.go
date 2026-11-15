package backup

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestABackupCopiesWhatChangedAndKeepsWhatWentForAWhile(t *testing.T) {
	data, to := t.TempDir(), t.TempDir()
	write(t, filepath.Join(data, "docs", "a.md"), "# a")
	write(t, filepath.Join(data, "docs", "sub", "b.pdf"), "pdf")
	write(t, filepath.Join(data, ".stow", "models", "big.onnx"), "model") // made again: left out
	write(t, filepath.Join(data, ".stow", "server.log"), "log")
	write(t, filepath.Join(data, ".stow", "doc-versions", "a-v1.md"), "# a, before")
	day := time.Date(2026, 11, 15, 3, 0, 0, 0, time.Local)
	job := Job{Data: data, To: to, Hidden: ".stow", Skip: []string{".stow/models", "*.log"}, Now: func() time.Time { return day }}

	r, err := Run(context.Background(), job)
	if err != nil || r.Copied != 3 || r.Same != 0 {
		t.Fatalf("first: %+v %v", r, err)
	}
	for _, p := range []string{"docs/a.md", "docs/sub/b.pdf", ".stow/doc-versions/a-v1.md"} {
		if _, err := os.Stat(filepath.Join(to, p)); err != nil {
			t.Errorf("%s not in the backup", p)
		}
	}
	for _, p := range []string{".stow/models/big.onnx", ".stow/server.log"} {
		if _, err := os.Stat(filepath.Join(to, p)); err == nil {
			t.Errorf("%s is made again: not to be in the backup", p)
		}
	}

	// the second time only what changed; what went from the data moves aside
	later := time.Now().Add(time.Minute)
	write(t, filepath.Join(data, "docs", "a.md"), "# a, changed")
	os.Chtimes(filepath.Join(data, "docs", "a.md"), later, later)
	os.Remove(filepath.Join(data, "docs", "sub", "b.pdf"))
	r, err = Run(context.Background(), job)
	if err != nil || r.Copied != 1 || r.Same != 1 || r.Gone != 1 {
		t.Fatalf("second: %+v %v", r, err)
	}
	if b, _ := os.ReadFile(filepath.Join(to, "docs", "a.md")); string(b) != "# a, changed" {
		t.Errorf("the changed file: %q", b)
	}
	aside := filepath.Join(to, Meta, gone, "2026-11-15", "docs", "sub", "b.pdf")
	if _, err := os.Stat(aside); err != nil {
		t.Errorf("the deleted file is not kept aside: %v", err)
	}
	if _, err := os.Stat(filepath.Join(to, "docs", "sub")); err == nil {
		t.Error("the folder left empty stays")
	}

	// past the time kept, it goes
	job.Now = func() time.Time { return day.AddDate(0, 0, 31) }
	if _, err := Run(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(aside); err == nil {
		t.Error("kept past 30 days")
	}
}

func TestADatabaseWrittenToMeanwhileIsTakenWhole(t *testing.T) {
	data, to := t.TempDir(), t.TempDir()
	path := filepath.Join(data, ".stow", "stow.db")
	os.MkdirAll(filepath.Dir(path), 0o755)
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(60000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE things (id INTEGER PRIMARY KEY, body TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200; i++ {
		db.Exec(`INSERT INTO things (body) VALUES (?)`, "before")
	}
	// written to all the while the backup runs
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				db.Exec(`INSERT INTO things (body) VALUES (?)`, "meanwhile")
			}
		}
	}()
	r, err := Run(context.Background(), Job{Data: data, To: to, Hidden: ".stow"})
	close(stop)
	wg.Wait()
	if err != nil || r.DBs != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	for _, end := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(filepath.Join(to, ".stow", "stow.db"+end)); err == nil {
			t.Errorf("the backup carries %s: the copy is to be whole by itself", end)
		}
	}
	copied, err := sql.Open("sqlite", "file:"+filepath.Join(to, ".stow", "stow.db")+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer copied.Close()
	var ok string
	var n int
	copied.QueryRow(`PRAGMA integrity_check`).Scan(&ok)
	copied.QueryRow(`SELECT count(*) FROM things`).Scan(&n)
	if ok != "ok" || n < 200 {
		t.Fatalf("the copy: integrity %q, %d rows", ok, n)
	}
}

func TestABackupInsideTheDataIsRefused(t *testing.T) {
	data := t.TempDir()
	if _, err := Run(context.Background(), Job{Data: data, To: filepath.Join(data, "backup")}); err == nil {
		t.Fatal("a backup inside the data folder would copy itself")
	}
}
