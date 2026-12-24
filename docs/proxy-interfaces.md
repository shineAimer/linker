# Binding proxy connections to network interfaces

Set `proxy_interfaces` at the top level of the profile. Use the interface
names reported by your OS, in order of preference. For example, on Windows
with these two adapter names, use the following setting.

```yaml
proxy_interfaces: ["Ethernet", "Wi-Fi"]
```

The embedded core checks each new proxy socket against this list. It skips
missing, down, loopback and point-to-point interfaces. The first usable
interface is preferred. A failed socket open can try the next interface
while the request has time left. If none works, the operation fails.
Omitting the list or setting it to `[]` restores the original routing.

Only list adapters you intend to use. Names are explicit, so a virtual
Ethernet adapter can also be selected if named. A renamed adapter needs
an updated entry. Existing connections do not migrate between interfaces.

For a chain, only the connection to the first proxy is bound. Later hops
still use `via`. DIRECT traffic, DNS transport and the system route table
keep their existing behaviour. In particular, an OS DNS query can still
follow a VPN. Use a matching build of the embedded core to run this profile.
