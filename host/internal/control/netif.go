package control

import (
	"encoding/base64"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/bal16/thumbwave/host/internal/transport"
)

var excludedInterfacePrefixes = []string{
	"lo", "docker", "br-", "veth", "virbr", "tailscale", "wg", "tun", "tap", "cni", "flannel", "podman", "kube", "zt",
}

// FilterLANInterfaces returns up, non-loopback LAN and USB tethering interfaces,
// excluding Docker/VPN/virtual bridge interfaces.
func FilterLANInterfaces(ifaces []net.Interface) []net.Interface {
	var out []net.Interface
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		if isExcludedInterface(ifc.Name) {
			continue
		}
		out = append(out, ifc)
	}
	return out
}

func isExcludedInterface(name string) bool {
	lower := strings.ToLower(name)
	for _, prefix := range excludedInterfacePrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

// CandidateHosts collects LAN/USB ip:port candidates for pairing URIs (IPv4 preferred, IPv6 bracketed).
func CandidateHosts(ifaces []net.Interface, tcpPort int) []string {
	portStr := strconv.Itoa(tcpPort)
	var v4, v6 []string
	for _, ifc := range FilterLANInterfaces(ifaces) {
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil || ipNet.IP.IsLoopback() || ipNet.IP.IsLinkLocalUnicast() {
				continue
			}
			if ip4 := ipNet.IP.To4(); ip4 != nil {
				v4 = append(v4, net.JoinHostPort(ip4.String(), portStr))
			} else {
				v6 = append(v6, net.JoinHostPort(ipNet.IP.String(), portStr))
			}
		}
	}
	return append(v4, v6...)
}

// MDNSTXTRecords builds the _thumbwave._tcp TXT records per docs/PROTOCOL.md Section 1.1.
func MDNSTXTRecords(hostName string, hostPubKey []byte) []string {
	fpLen := min(8, len(hostPubKey))
	return []string{
		fmt.Sprintf("v=%d", transport.ProtocolVersion),
		"name=" + hostName,
		"pk=" + base64.RawURLEncoding.EncodeToString(hostPubKey[:fpLen]),
	}
}
