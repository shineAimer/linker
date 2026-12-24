package sysproxy

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows/registry"
)

type winSettings struct{}

func init() { native = winSettings{} }

func (winSettings) read() (values, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettings, registry.QUERY_VALUE)
	if err != nil {
		return values{}, err
	}
	defer k.Close()
	var v values
	server, typ, err := k.GetStringValue("ProxyServer")
	if err == nil {
		if typ != registry.SZ {
			return v, fmt.Errorf("unsupported proxy server format")
		}
		v.Server, v.HasServer = server, true
	} else if !errors.Is(err, registry.ErrNotExist) {
		return v, err
	}
	en, typ, err := k.GetIntegerValue("ProxyEnable")
	if err == nil {
		if typ != registry.DWORD || en > 1 {
			return v, fmt.Errorf("unsupported proxy enable value")
		}
		v.Enabled, v.HasEnabled = en == 1, true
	} else if !errors.Is(err, registry.ErrNotExist) {
		return v, err
	}
	pac, _, err := k.GetStringValue("AutoConfigURL")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return v, err
	}
	v.PAC = pac != ""
	return v, nil
}

func (winSettings) server(server string, present bool) error {
	k, err := open()
	if err != nil {
		return err
	}
	defer k.Close()
	if !present {
		return k.DeleteValue("ProxyServer")
	}
	return k.SetStringValue("ProxyServer", server)
}
func (winSettings) enabled(on, present bool) error {
	k, err := open()
	if err != nil {
		return err
	}
	defer k.Close()
	if !present {
		return k.DeleteValue("ProxyEnable")
	}
	var flag uint32
	if on {
		flag = 1
	}
	return k.SetDWordValue("ProxyEnable", flag)
}
func (winSettings) notify() { notify() }
