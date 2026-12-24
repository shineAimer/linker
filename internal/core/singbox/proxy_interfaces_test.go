package singbox

import (
	"context"
	"errors"
	"net"
	"testing"

	N "github.com/sagernet/sing/common/network"
)

func TestInterfacePriorityAndFailure(t *testing.T) {
	paths := []boundPath{{name: "wired"}, {name: "wifi"}}
	flags := map[string]net.Flags{"wired": net.FlagUp, "wifi": net.FlagUp}
	lookup := func(name string) (*net.Interface, error) {
		f, ok := flags[name]
		if !ok {
			return nil, errors.New("missing")
		}
		return &net.Interface{Name: name, Flags: f}, nil
	}
	calls := 0
	open := func(N.Dialer) (int, error) {
		calls++
		if calls == 1 {
			return 0, errors.New("unreachable")
		}
		return calls, nil
	}
	if n, err := tryBound(t.Context(), paths, lookup, open); err != nil || n != 2 {
		t.Fatalf("expected second path: %d, %v", n, err)
	}
	flags["wired"] = 0
	flags["wifi"] = net.FlagUp | net.FlagPointToPoint
	if _, err := tryBound(t.Context(), paths, lookup, open); err == nil || calls != 2 {
		t.Fatal("must fail closed")
	}
	delete(flags, "wired")
	flags["wifi"] = net.FlagUp
	if n, err := tryBound(t.Context(), paths, lookup, open); err != nil || n != 3 {
		t.Fatalf("expected wifi: %d, %v", n, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := tryBound(ctx, paths, lookup, open); !errors.Is(err, context.Canceled) || calls != 3 {
		t.Fatal("canceled connection retried")
	}
}
