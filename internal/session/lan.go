package session

import (
	"net"
	"net/netip"
	"strings"
)

// localLANSubnets returns the IP subnets of active, non-loopback,
// non-point-to-point network interfaces, excluding invalid or /0 default routes.
func localLANSubnets() []*net.IPNet {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var subnets []*net.IPNet
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		if iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if iface.Flags&net.FlagPointToPoint != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipnet, ok := addr.(*net.IPNet)
			if !ok || ipnet == nil || ipnet.IP == nil {
				continue
			}
			if ipnet.IP.IsUnspecified() {
				continue
			}
			ones, bits := ipnet.Mask.Size()
			if ones == 0 || bits == 0 {
				continue
			}
			subnets = append(subnets, ipnet)
		}
	}
	return subnets
}

// isSameLANIP reports whether remoteIP is a loopback address or falls within
// any of localSubnets. IPv4-mapped IPv6 addresses and IPv6 zones are normalized.
func isSameLANIP(remoteIP string, localSubnets []*net.IPNet) bool {
	raw := strings.TrimSpace(remoteIP)
	if raw == "" {
		return false
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return false
	}
	addr = addr.WithZone("").Unmap()
	if addr.IsUnspecified() {
		return false
	}
	if addr.IsLoopback() {
		return true
	}

	ip := net.IP(addr.AsSlice())
	isV4 := addr.Is4()
	for _, subnet := range localSubnets {
		if subnet == nil || subnet.IP == nil {
			continue
		}
		ones, bits := subnet.Mask.Size()
		if ones == 0 || bits == 0 {
			continue
		}
		subIP4 := subnet.IP.To4()
		if isV4 != (subIP4 != nil) {
			continue
		}
		candidate := subnet
		if isV4 && len(subnet.IP) != net.IPv4len {
			mask := subnet.Mask
			if len(mask) == net.IPv6len {
				mask = mask[12:]
			}
			candidate = &net.IPNet{IP: subIP4, Mask: mask}
		}
		if candidate.Contains(ip) {
			return true
		}
	}
	return false
}

func defaultIsSameLAN(remoteIP string) bool {
	return isSameLANIP(remoteIP, localLANSubnets())
}
