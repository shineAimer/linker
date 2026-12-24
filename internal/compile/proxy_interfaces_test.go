package compile

import (
	"github.com/chenhg5/linker/internal/core"
	"github.com/chenhg5/linker/internal/profile"
	"testing"
)

func TestProxyInterfacesFirstHopOnly(t *testing.T) {
	const y = `
mode: rule
proxy_interfaces: [wired, wifi]
dns:
  proxy_server: [system]
proxies:
  - {name: entry, type: socks, server: node.example.org, port: 1080}
  - {name: exit, type: http, server: 203.0.113.10, port: 8888}
via: {exit: entry}
rules: ["MATCH,exit"]
`
	m := build(t, y, Options{})
	tags := map[string]map[string]any{}
	for _, item := range m["outbounds"].([]any) {
		ob := item.(map[string]any)
		tags[ob["tag"].(string)] = ob
	}
	tag := core.TypeProxyInterfaces
	if tags["entry"]["detour"] != tag || tags["exit"]["detour"] != "entry" || tags["DIRECT"]["detour"] != nil ||
		tags[tag]["resolver"] != TagDNSProxyServer || tags["entry"]["domain_resolver"] != nil {
		t.Fatalf("unexpected detours: %v", tags)
	}
}
func TestProxyInterfacesRejectInvalid(t *testing.T) {
	for _, names := range [][]string{{""}, {"eth0", "eth0"}, {" "}} {
		p := profile.Default()
		p.ProxyInterfaces = names
		if _, err := p.Resolve(nil); err == nil {
			t.Fatalf("accepted %q", names)
		}
	}
}
