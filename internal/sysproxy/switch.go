package sysproxy

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
)

// Only these two values are ever changed. In particular, keep the existing
// intranet exceptions, PAC configuration, WinHTTP and VPN settings intact.
type values struct {
	Server     string
	HasServer  bool
	Enabled    bool
	HasEnabled bool
	PAC        bool
}

type settings interface {
	read() (values, error)
	server(string, bool) error
	enabled(bool, bool) error
	notify()
}

type checkpoint struct {
	Before values
	Target string
}

// Switch persists the previous proxy before changing any setting. Operations
// are serialized in the daemon. Another proxy taking ownership wins.
type Switch struct {
	mu   sync.Mutex
	path string
	os   settings
}

var native settings

func NewSwitch(home string, configured bool) *Switch {
	if native == nil || home == "" {
		return nil
	}
	sw := &Switch{path: filepath.Join(home, "proxy-restore.json"), os: native}
	if _, err := os.Stat(sw.path); !configured && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return sw
}

func (s *Switch) load() (*checkpoint, error) {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var cp checkpoint
	if json.Unmarshal(b, &cp) != nil || cp.Target == "" || cp.Before.PAC || cp.Before.Enabled && !cp.Before.HasEnabled || cp.Before.Server != "" && !cp.Before.HasServer {
		return nil, errors.New("invalid proxy restore file")
	}
	return &cp, nil
}

func (s *Switch) save(cp checkpoint) error {
	b, err := json.Marshal(cp)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), ".proxy-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), s.path)
}

func (s *Switch) Get() (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, err := s.os.read()
	return Status{Enabled: v.Enabled, Server: v.Server}, err
}

func (s *Switch) Enable(host string, port int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ip := net.ParseIP(host); (ip == nil || !ip.IsLoopback()) && host != "localhost" || port < 1 || port > 65535 {
		return errors.New("switch requires a loopback listener")
	}
	target := net.JoinHostPort(host, strconv.Itoa(port))
	v, err := s.os.read()
	if err != nil {
		return err
	}
	if v.PAC {
		return errors.New("automatic proxy script is active")
	}
	cp, err := s.load()
	if err != nil {
		return err
	}
	if cp != nil {
		if cp.Target == target && v.Server == target && v.Enabled {
			return nil
		}
		if v.Server == cp.Target {
			return errors.New("restore the pending proxy first")
		}
		if err = os.Remove(s.path); err != nil {
			return err
		}
	}
	if v.Enabled && v.Server == target {
		return errors.New("proxy already points at this port without a saved owner")
	}
	cp = &checkpoint{Before: v, Target: target}
	if err = s.save(*cp); err != nil {
		return err
	}
	if cur, e := s.os.read(); e != nil || cur != v {
		return errors.Join(errors.New("proxy changed before switch"), e, os.Remove(s.path))
	}
	if err = s.os.server(target, true); err == nil && !v.Enabled {
		cur, e := s.os.read()
		if e != nil {
			err = e
		} else if cur.Server != target || cur.PAC {
			err = errors.New("proxy changed during switch")
		} else {
			err = s.os.enabled(true, true)
		}
	}
	if err == nil {
		cur, e := s.os.read()
		if e != nil {
			err = e
		} else if !cur.Enabled || cur.Server != target || cur.PAC {
			err = errors.New("proxy switch verification failed")
		}
	}
	if err != nil {
		return errors.Join(err, s.restore(cp))
	}
	s.os.notify()
	return nil
}

func (s *Switch) Disable() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp, err := s.load()
	if err != nil || cp == nil {
		return err
	}
	return s.restore(cp)
}

func (s *Switch) restore(cp *checkpoint) error {
	cur, err := s.os.read()
	if err != nil {
		return err
	}
	// Do not turn a different proxy off, even on a delayed quit or crash recovery.
	if cur.Server != cp.Target {
		return os.Remove(s.path)
	}
	old := cp.Before
	// Restore the enable flag first so that the target remains identifiable
	// if restoring the server fails or the process is interrupted.
	if !old.Enabled && (cur.Enabled || cur.HasEnabled != old.HasEnabled) {
		if err = s.os.enabled(false, old.HasEnabled); err != nil {
			return err
		}
	}
	cur, err = s.os.read()
	if err != nil {
		return err
	}
	if cur.Server != cp.Target {
		return os.Remove(s.path)
	}
	if err = s.os.server(old.Server, old.HasServer); err != nil {
		return err
	}
	s.os.notify()
	cur, err = s.os.read()
	if err != nil {
		return err
	}
	if cur.Server != old.Server || cur.HasServer != old.HasServer || (!old.Enabled && (cur.Enabled || cur.HasEnabled != old.HasEnabled)) {
		return fmt.Errorf("proxy restoration failed verification")
	}
	return os.Remove(s.path)
}
