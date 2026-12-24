package singbox

import (
	"context"
	"errors"
	"fmt"
	"github.com/chenhg5/linker/internal/budget"
	"github.com/sagernet/sing/service"
	"net"
	"strings"

	"github.com/chenhg5/linker/internal/core"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/common/dialer"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

type interfaceOptions struct {
	Limit      int64    `json:"limit_bytes,omitempty"`
	Interfaces []string `json:"interfaces"`
	Resolver   string   `json:"resolver,omitempty"`
}

type boundPath struct {
	name   string
	dialer N.Dialer
}

type interfaceOutbound struct {
	meter *budget.Store
	limit int64
	outbound.Adapter
	paths []boundPath
}

func newInterfaceOutbound(ctx context.Context, _ adapter.Router, _ log.ContextLogger, tag string, options interfaceOptions) (adapter.Outbound, error) {
	out := &interfaceOutbound{Adapter: outbound.NewAdapter(core.TypeProxyInterfaces, tag, []string{N.NetworkTCP, N.NetworkUDP}, nil)}
	out.limit = options.Limit
	out.meter = service.FromContext[*budget.Store](ctx)
	if len(options.Interfaces) == 0 {
		return nil, errors.New("missing proxy interfaces")
	}
	for _, name := range options.Interfaces {
		if strings.TrimSpace(name) == "" {
			return nil, errors.New("empty proxy interface")
		}
		var opts option.DialerOptions
		opts.BindInterface = name
		if options.Resolver != "" {
			opts.DomainResolver = &option.DomainResolveOptions{Server: options.Resolver}
		}
		d, err := dialer.New(ctx, opts, true)
		if err != nil {
			return nil, fmt.Errorf("proxy interface %q: %w", name, err)
		}
		out.paths = append(out.paths, boundPath{name, d})
	}
	return out, nil
}

// Recheck link state for each socket. Never retry with the system default.
func tryBound[T any](ctx context.Context, paths []boundPath, lookup func(string) (*net.Interface, error), open func(N.Dialer) (T, error)) (T, error) {
	var zero T
	var errs []error
	for _, p := range paths {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		iface, err := lookup(p.name)
		if err != nil || iface.Flags&net.FlagUp == 0 || iface.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		conn, err := open(p.dialer)
		if err == nil {
			return conn, nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", p.name, err))
	}
	if len(errs) == 0 {
		return zero, errors.New("no configured proxy interface is up")
	}
	return zero, errors.Join(errs...)
}

func (o *interfaceOutbound) DialContext(ctx context.Context, network string, dest M.Socksaddr) (net.Conn, error) {
	if o.limit > 0 && !o.meter.Available(o.limit) {
		return nil, budget.ErrLimit
	}
	conn, err := tryBound(ctx, o.paths, net.InterfaceByName, func(d N.Dialer) (net.Conn, error) { return d.DialContext(ctx, network, dest) })
	if err == nil && o.limit > 0 {
		return o.meter.Stream(conn, o.limit, N.NetworkName(network) == N.NetworkUDP), nil
	}
	return conn, err
}

func (o *interfaceOutbound) ListenPacket(ctx context.Context, dest M.Socksaddr) (net.PacketConn, error) {
	if o.limit > 0 && !o.meter.Available(o.limit) {
		return nil, budget.ErrLimit
	}
	conn, err := tryBound(ctx, o.paths, net.InterfaceByName, func(d N.Dialer) (net.PacketConn, error) { return d.ListenPacket(ctx, dest) })
	if err == nil && o.limit > 0 {
		return o.meter.Packet(conn, o.limit), nil
	}
	return conn, err
}
