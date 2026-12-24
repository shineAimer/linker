package budget

import "net"

type stream struct {
	net.Conn
	store *Store
	limit int64
	udp   bool
}

func (s *Store) Stream(c net.Conn, limit int64, udp bool) net.Conn {
	return &stream{c, s, limit, udp}
}
func (c *stream) Read(b []byte) (int, error) {
	if !c.store.Available(c.limit) {
		return 0, ErrLimit
	}
	n, err := c.Conn.Read(b)
	if n > 0 {
		if allowed, e := c.store.claim(c.limit, n, false, c.udp); e != nil {
			return allowed, e
		}
	}
	return n, err
}
func (c *stream) Write(b []byte) (int, error) {
	allowed, e := c.store.claim(c.limit, len(b), true, c.udp)
	if allowed == 0 {
		return 0, e
	}
	n, err := c.Conn.Write(b[:allowed])
	if err != nil {
		return n, err
	}
	return n, e
}

type packet struct {
	net.PacketConn
	store *Store
	limit int64
}

func (s *Store) Packet(c net.PacketConn, limit int64) net.PacketConn { return &packet{c, s, limit} }
func (p *packet) ReadFrom(b []byte) (int, net.Addr, error) {
	if !p.store.Available(p.limit) {
		return 0, nil, ErrLimit
	}
	n, a, err := p.PacketConn.ReadFrom(b)
	if n > 0 {
		if _, e := p.store.claim(p.limit, n, false, true); e != nil {
			return 0, nil, e
		}
	}
	return n, a, err
}
func (p *packet) WriteTo(b []byte, a net.Addr) (int, error) {
	if _, err := p.store.claim(p.limit, len(b), true, true); err != nil {
		return 0, err
	}
	return p.PacketConn.WriteTo(b, a)
}
