package singbox

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/chenhg5/linker/internal/budget"
	M "github.com/sagernet/sing/common/metadata"
)

type trialHop struct {
	fakeMember
	attempts int
	failed   bool
}

func (h *trialHop) DialContext(context.Context, string, M.Socksaddr) (net.Conn, error) {
	h.attempts++
	if h.failed {
		return nil, errors.New("dial failed")
	}
	c, peer := net.Pipe()
	peer.Close()
	return c, nil
}

func TestPrimaryOnlyRecovery(t *testing.T) {
	f := newTestFallback("cheap", "paid")
	f.primaryOnly = true
	f.meter = budget.Open(t.TempDir())
	f.backupLimit = 100
	a, b := &trialHop{fakeMember: fakeMember{tag: "cheap"}}, &trialHop{fakeMember: fakeMember{tag: "paid"}}
	f.members[0], f.members[1] = a, b
	call := func(ok bool) {
		t.Helper()
		c, e := f.DialContext(t.Context(), "tcp", M.Socksaddr{})
		if c != nil {
			c.Close()
		}
		if ok != (e == nil) {
			t.Fatal(e)
		}
	}
	call(true)
	if a.attempts != 1 || b.attempts != 0 {
		t.Fatal("used backup while healthy")
	}
	a.failed = true
	call(true)
	call(true)
	if b.attempts != 2 || a.attempts != 2 {
		t.Fatal(a.attempts, b.attempts)
	}
	if err := f.meter.Calibrate(100, time.Now()); err != nil {
		t.Fatal(err)
	}
	call(false)
	if b.attempts != 2 {
		t.Fatal("used exhausted backup")
	}
	a.failed = false
	call(true)
	if f.Selected("").Tag() != "cheap" {
		t.Fatal("did not recover")
	}
}
