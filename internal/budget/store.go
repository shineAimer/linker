// Package budget tracks one shared allowance per Linker home.
package budget

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Config struct {
	Name  string   `yaml:"name" json:"name"`
	Limit int64    `yaml:"limit_bytes" json:"limit_bytes"`
	Nodes []string `yaml:"nodes" json:"nodes"`
}

type Reading struct {
	Baseline int64     `json:"baseline_bytes"`
	Up       int64     `json:"uploaded_bytes"`
	Down     int64     `json:"downloaded_bytes"`
	AsOf     time.Time `json:"baseline_at"`
}

func (r Reading) used() int64 { return r.Baseline + r.Up + r.Down }

type Status struct {
	Interval     string `json:"interval,omitempty"`
	Subscription string `json:"subscription,omitempty"`
	ResetDay     int    `json:"reset_day,omitempty"`
	ProviderUsed *int64 `json:"provider_used_bytes,omitempty"`
	SyncedAt     string `json:"synced_at,omitempty"`
	SyncFailed   bool   `json:"sync_failed,omitempty"`
	Reading
	Name         string `json:"name"`
	Limit        int64  `json:"limit_bytes"`
	Remaining    int64  `json:"remaining_bytes"`
	Blocked      bool   `json:"blocked"`
	Warning      bool   `json:"warning"`
	StorageError bool   `json:"storage_error,omitempty"`
}

// One store survives core reloads. Only counters and the baseline time are persisted.
type Store struct {
	mu     sync.Mutex
	path   string
	r      Reading
	failed bool
	timer  *time.Timer
}

const MaxBytes int64 = (1 << 53) - 1

var ErrLimit = errors.New("metered proxy budget exhausted or unavailable")

func Open(home string) *Store {
	s := &Store{path: filepath.Join(home, "traffic-budget.json")}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		s.r.AsOf = time.Now()
		return s
	}
	var r Reading
	if err != nil || json.Unmarshal(b, &r) != nil || r.AsOf.IsZero() || r.Baseline < 0 || r.Up < 0 || r.Down < 0 || r.Baseline > MaxBytes || r.Up > MaxBytes || r.Down > MaxBytes || r.used() > MaxBytes {
		s.failed = true
	} else {
		s.r = r
	}
	return s
}

func (s *Store) Status(c *Config) *Status {
	if c == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	left := max(int64(0), c.Limit-s.r.used())
	return &Status{Reading: s.r, Name: c.Name, Limit: c.Limit, Remaining: left, Blocked: s.failed || left == 0, Warning: left <= c.Limit/10, StorageError: s.failed}
}

func (s *Store) save(r Reading) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), ".meter-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), s.path)
}

// Calibrate starts counting from an external reading. Zero starts a new period.
func (s *Store) Calibrate(n int64, at time.Time) error {
	if n < 0 || n > MaxBytes || at.IsZero() {
		return errors.New("invalid traffic reading")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r := Reading{Baseline: n, AsOf: at}
	if err := s.save(r); err != nil {
		return err
	}
	s.r = r
	s.failed = false
	return nil
}

func (s *Store) Flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer == nil {
		return
	}
	s.timer.Stop()
	s.timer = nil
	if err := s.save(s.r); err != nil {
		s.failed = true
	}
}

func (s *Store) Available(limit int64) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.failed && s.r.used() < limit
}

// Account for the outer transport once, even for a multi-hop chain.
// Datagram writes are all-or-nothing. Never hold the lock over network I/O.
func (s *Store) claim(limit int64, n int, up, packet bool) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	left := limit - s.r.used()
	if s.failed || left <= 0 || packet && int64(n) > left {
		return 0, ErrLimit
	}
	charged := min(int64(n), left)
	if up {
		s.r.Up += charged
	} else {
		s.r.Down += charged
	}
	if s.timer == nil {
		s.timer = time.AfterFunc(time.Second, s.Flush)
	}
	if charged < int64(n) {
		return int(charged), ErrLimit
	}
	return n, nil
}

// period returns the most recent local reset date. Short months use their
// last day. Expiry is never treated as a reset date.
func period(at time.Time, day int) time.Time {
	t := at.Local()
	start := func(m time.Month) time.Time {
		last := time.Date(t.Year(), m+1, 0, 0, 0, 0, 0, t.Location()).Day()
		return time.Date(t.Year(), m, min(day, last), 0, 0, 0, 0, t.Location())
	}
	if d := start(t.Month()); !t.Before(d) {
		return d
	}
	return start(t.Month() - 1)
}

// Reconcile cannot grant extra allowance from a delayed provider report.
// Only an explicit reset day AND a new provider reading can reopen the cap.
// Retain traffic recorded during the download and ignore superseded requests.
func (s *Store) Reconcile(used int64, at time.Time, day int, before Reading) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if day < 0 || day > 31 || used < 0 || used > MaxBytes || at.IsZero() || s.failed {
		return errors.New("invalid plan reading or meter unavailable")
	}
	if !s.r.AsOf.Equal(before.AsOf) || !at.After(s.r.AsOf) {
		return nil
	}
	fresh := day > 0 && before.AsOf.Before(period(at, day))
	if !fresh && used < before.used() {
		return nil
	}
	r := Reading{Baseline: used, Up: s.r.Up - before.Up, Down: s.r.Down - before.Down, AsOf: at}
	if r.Up < 0 || r.Down < 0 || r.used() > MaxBytes {
		return errors.New("invalid in-flight usage")
	}
	if err := s.save(r); err != nil {
		s.failed = true
		return err
	}
	s.r = r
	return nil
}

func (s *Store) Snapshot() Reading { s.mu.Lock(); defer s.mu.Unlock(); return s.r }
