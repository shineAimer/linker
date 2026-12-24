package sysproxy

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type fakeSettings struct {
	v      values
	fail   bool
	writes int
}

func (f *fakeSettings) read() (values, error) { return f.v, nil }
func (f *fakeSettings) server(s string, p bool) error {
	f.writes++
	f.v.Server = s
	f.v.HasServer = p
	return nil
}
func (f *fakeSettings) enabled(e, p bool) error {
	if f.fail {
		return errors.New("access denied")
	}
	f.writes++
	f.v.Enabled = e
	f.v.HasEnabled = p
	return nil
}
func (f *fakeSettings) notify() {}
func TestSwitchRestore(t *testing.T) {
	for _, before := range []values{{}, {HasEnabled: true, HasServer: true, Server: "127.0.0.1:7897"}, {HasEnabled: true, HasServer: true, Server: "http=localhost:7897;https=localhost:7897", Enabled: true}} {
		f := &fakeSettings{v: before}
		path := filepath.Join(t.TempDir(), "restore")
		s := &Switch{os: f, path: path}
		if err := s.Disable(); err != nil || f.writes != 0 {
			t.Fatal("touched existing proxy")
		}
		for range 2 {
			if err := s.Enable("127.0.0.1", 27890); err != nil || !f.v.Enabled || f.v.Server != "127.0.0.1:27890" {
				t.Fatal("switch", err)
			}
		}
		// Recover with a new instance, without relying on process memory.
		next := &Switch{os: f, path: path}
		if err := next.Disable(); err != nil || f.v != before {
			t.Fatal("restore", f.v, err)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("checkpoint left")
		}
	}
}
func TestSwitchOwnership(t *testing.T) {
	f := &fakeSettings{v: values{PAC: true}}
	s := &Switch{os: f, path: filepath.Join(t.TempDir(), "restore")}
	if s.Enable("127.0.0.1", 27890) == nil || f.writes != 0 {
		t.Fatal("PAC overwritten")
	}
	f.v = values{}
	f.fail = true
	if s.Enable("127.0.0.1", 27890) == nil || f.v != (values{}) {
		t.Fatal("partial write not rolled back")
	}
	f.fail = false
	if err := s.Enable("127.0.0.1", 27890); err != nil {
		t.Fatal(err)
	}
	f.v.Server = "localhost:1234"
	writes := f.writes
	if err := s.Disable(); err != nil || f.writes != writes {
		t.Fatal("changed third-party settings")
	}
	if err := os.WriteFile(s.path, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if s.Enable("127.0.0.1", 27890) == nil || s.Disable() == nil || f.writes != writes {
		t.Fatal("damaged checkpoint")
	}
}
