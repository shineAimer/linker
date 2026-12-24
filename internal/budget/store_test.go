package budget

import (
	"bytes"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestBudgetSharedAndDurable(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	cfg := &Config{Name: "plan", Limit: 100}
	if err := s.Calibrate(80, time.Now()); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 30 {
		wg.Add(1)
		go func() { defer wg.Done(); s.claim(100, 1, true, false) }()
	}
	wg.Wait()
	s.Flush()
	b := Open(dir).Status(cfg)
	if b.Up != 20 || b.Remaining != 0 || !b.Blocked || !b.Warning {
		t.Fatal(b)
	}
	if err := s.Calibrate(0, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !Open(dir).Available(100) {
		t.Fatal("reset not persisted")
	}
	if n, e := s.claim(100, 101, true, true); !errors.Is(e, ErrLimit) || n != 0 {
		t.Fatal("partial packet")
	}
	s.claim(100, 90, false, false)
	if b := s.Status(cfg); !b.Warning || b.Blocked || b.Down != 90 {
		t.Fatal(b)
	}
	s.Flush()
	if err := os.WriteFile(filepath.Join(dir, "traffic-budget.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if Open(dir).Available(100) {
		t.Fatal("bad state must fail closed")
	}
}

type transport struct {
	net.Conn
	buf bytes.Buffer
}

func (t *transport) Read(p []byte) (int, error)  { return t.buf.Read(p) }
func (t *transport) Write(p []byte) (int, error) { return t.buf.Write(p) }
func TestBudgetExistingStream(t *testing.T) {
	s := Open(t.TempDir())
	defer s.Flush()
	raw := &transport{}
	c := s.Stream(raw, 7, false)
	if n, e := c.Write([]byte("test")); n != 4 || e != nil {
		t.Fatal(n, e)
	}
	data := make([]byte, 8)
	if n, e := c.Read(data); n != 3 || !errors.Is(e, ErrLimit) {
		t.Fatal(n, e)
	}
	if n, e := io.WriteString(c, "more"); n != 0 || !errors.Is(e, ErrLimit) {
		t.Fatal(n, e)
	}
	if raw.buf.Len() != 0 {
		t.Fatal("sent after cap")
	}
}

func TestReconcileProviderUsage(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	at := time.Date(2026, 1, 31, 15, 0, 0, 0, time.Local)
	if err := s.Calibrate(90, at); err != nil {
		t.Fatal(err)
	}
	old := s.Snapshot()
	s.claim(100, 2, true, false)
	if err := s.Reconcile(5, at.Add(time.Hour), 31, old); err != nil || s.Snapshot().used() != 92 {
		t.Fatal("stale report", err)
	}
	if err := s.Reconcile(95, at.Add(time.Hour), 31, old); err != nil || s.Snapshot().used() != 97 {
		t.Fatal("in-flight", err)
	}
	next := time.Date(2026, 2, 28, 0, 0, 1, 0, time.Local)
	if err := s.Reconcile(2, next, 0, s.Snapshot()); err != nil || s.Snapshot().used() != 97 {
		t.Fatal("unknown reset date", err)
	}
	if err := s.Reconcile(2, next, 31, s.Snapshot()); err != nil || s.Snapshot().used() != 2 {
		t.Fatal("short month", err)
	}
	if err := s.Reconcile(100, next.Add(time.Hour), 31, old); err != nil || s.Snapshot().used() != 2 {
		t.Fatal("concurrent fetch", err)
	}
	s.Flush()
	if Open(dir).Snapshot().used() != 2 {
		t.Fatal("restart")
	}
}
