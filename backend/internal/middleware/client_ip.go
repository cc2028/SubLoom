package middleware

import (
	"net"
	"net/netip"
	"strings"

	"github.com/gin-gonic/gin"
)

var defaultTrustedProxyCIDRs = []string{
	"127.0.0.0/8",
	"10.0.0.0/8",
	"172.16.0.0/12",
	"192.168.0.0/16",
	"::1/128",
	"fc00::/7",
}

var defaultTrustedProxyPrefixes = mustParsePrefixes(defaultTrustedProxyCIDRs)

func mustParsePrefixes(cidrs []string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, s := range cidrs {
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// DefaultTrustedProxies returns the default private and loopback CIDRs trusted as reverse proxies.
func DefaultTrustedProxies() []string {
	out := make([]string, len(defaultTrustedProxyCIDRs))
	copy(out, defaultTrustedProxyCIDRs)
	return out
}

func parseAddr(raw string) (netip.Addr, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return netip.Addr{}, false
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func isTrustedProxyAddr(addr netip.Addr) bool {
	for _, p := range defaultTrustedProxyPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func isPrivateOrLocalAddr(addr netip.Addr) bool {
	return addr.IsPrivate() ||
		addr.IsLoopback() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsUnspecified()
}

// ClientIP returns the best-effort real client IP behind reverse proxies (e.g. Nginx -> Caddy -> Go).
// Proxy headers are only inspected when the direct peer IP belongs to a trusted private/loopback range.
func ClientIP(c *gin.Context) string {
	if c == nil || c.Request == nil {
		return ""
	}
	remoteAddr, hasRemote := parseAddr(c.Request.RemoteAddr)
	if hasRemote && !isTrustedProxyAddr(remoteAddr) {
		return remoteAddr.String()
	}

	ginIP := strings.TrimSpace(c.ClientIP())
	if addr, ok := parseAddr(ginIP); ok && !isPrivateOrLocalAddr(addr) {
		return addr.String()
	}

	var fallbackPrivate string

	// Inspect X-Forwarded-For from right to left (closest to furthest proxy).
	if xff := c.GetHeader("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			addr, ok := parseAddr(parts[i])
			if !ok {
				continue
			}
			if !isPrivateOrLocalAddr(addr) {
				return addr.String()
			}
			fallbackPrivate = addr.String()
		}
	}

	// Fallback to X-Real-IP / CF-Connecting-IP when X-Forwarded-For is absent or only contains private hops.
	for _, header := range []string{"X-Real-IP", "CF-Connecting-IP"} {
		if addr, ok := parseAddr(c.GetHeader(header)); ok {
			if !isPrivateOrLocalAddr(addr) {
				return addr.String()
			}
			if fallbackPrivate == "" {
				fallbackPrivate = addr.String()
			}
		}
	}

	if fallbackPrivate != "" {
		return fallbackPrivate
	}
	if ginIP != "" {
		return ginIP
	}
	if hasRemote {
		return remoteAddr.String()
	}
	return ""
}
