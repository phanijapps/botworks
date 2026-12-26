package boot

import "net"

// exposedBindFor reports whether a bind host puts the daemon beyond the
// loopback — and FAILS CLOSED: a wildcard ("0.0.0.0", "::"), the empty
// host of ":port" (every interface), any non-loopback IP, and anything the
// daemon cannot prove is loopback (a hostname, a scoped IPv6 address) read
// as exposed (memory-browse G1b, G2 P1-1).
func exposedBindFor(host string) bool {
	if host == "localhost" {
		return false
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsLoopback()
}
