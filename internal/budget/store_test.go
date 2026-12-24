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
