package backup

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/tidoly-com/stow/internal/disk"
)

// Runner keeps the backup going: where it goes — kept in the server's settings — and how the last one went;
// a backup a day, by itself, and one at once when asked.
type Runner struct {
	Data   string   // the data folder
	Hidden string   // its hidden folder's name: ".stow"
	Skip   []string // what is made again by itself (Job.Skip)
	// the server's settings, where the place and the last report are kept
	Get func(ctx context.Context, name string) string
	Set func(ctx context.Context, name, value string) error

	mu      sync.Mutex
	running bool
	wake    chan struct{}
}

const (
	placeSetting  = "backup-to"
	reportSetting = "backup-last"
	// a backup a day: once one is older than this, the next goes
	every = 24 * time.Hour
)

// ErrNoFolder: the place given is not a folder that can be written in.
var ErrNoFolder = errors.New("not a folder to write in")

// Place is where the backup goes; "" for none.
func (r *Runner) Place(ctx context.Context) string { return r.Get(ctx, placeSetting) }

// SetPlace chooses where the backup goes, "" for none. A place on the data's disk is refused (ErrSameDisk),
// and one inside the data folder.
func (r *Runner) SetPlace(ctx context.Context, dir string) error {
	if dir == "" {
		return r.Set(ctx, placeSetting, "")
	}
	if !filepath.IsAbs(dir) {
		return ErrNoFolder
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ErrNoFolder
	}
	f, err := os.CreateTemp(dir, ".stow-backup-check-")
	if err != nil {
		return ErrNoFolder
	}
	f.Close()
	os.Remove(f.Name())
	if same, err := disk.Same(dir, r.Data); err == nil && same {
		return ErrSameDisk
	}
	if err := r.Set(ctx, placeSetting, dir); err != nil {
		return err
	}
	r.poke()
	return nil
}

// Last is how the last backup went; nil before the first.
func (r *Runner) Last(ctx context.Context) *Report {
	var rep Report
	if json.Unmarshal([]byte(r.Get(ctx, reportSetting)), &rep) != nil || rep.At.IsZero() {
		return nil
	}
	return &rep
}

// Running tells whether a backup is going now.
func (r *Runner) Running() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

// Now starts a backup at once, if one is not going already.
func (r *Runner) Now() { r.poke() }

func (r *Runner) poke() {
	r.mu.Lock()
	if r.wake == nil {
		r.wake = make(chan struct{}, 1)
	}
	w := r.wake
	r.mu.Unlock()
	select {
	case w <- struct{}{}:
	default:
	}
}

// Keep runs until ctx ends: a backup when asked, and by itself once the last is a day old — a backup that
// failed (the disk unplugged) is tried again at the next look, an hour on.
func (r *Runner) Keep(ctx context.Context) {
	r.mu.Lock()
	if r.wake == nil {
		r.wake = make(chan struct{}, 1)
	}
	wake := r.wake
	r.mu.Unlock()
	for {
		asked := false
		select {
		case <-ctx.Done():
			return
		case <-wake:
			asked = true
		case <-time.After(time.Hour):
		}
		place := r.Place(ctx)
		if place == "" {
			continue
		}
		last := r.Last(ctx)
		if !asked && last != nil && time.Since(last.At) < every && last.Problem == "" {
			continue
		}
		if !asked && last != nil && last.Problem != "" && time.Since(last.At) < time.Hour {
			continue
		}
		r.run(ctx, place)
	}
}

func (r *Runner) run(ctx context.Context, place string) {
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return
	}
	r.running = true
	r.mu.Unlock()
	defer func() { r.mu.Lock(); r.running = false; r.mu.Unlock() }()
	rep, err := Run(ctx, Job{Data: r.Data, To: place, Hidden: r.Hidden, Skip: r.Skip})
	if err != nil {
		log.Printf("backup to %s: %v", place, err)
	} else {
		log.Printf("backup to %s: %d copied, %d the same, %d moved aside, %d databases, in %s", place, rep.Copied, rep.Same, rep.Gone, rep.DBs, rep.Took)
	}
	b, _ := json.Marshal(rep)
	r.Set(context.Background(), reportSetting, string(b))
}
