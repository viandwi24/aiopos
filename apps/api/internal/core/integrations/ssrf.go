package integrations

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"pos/api/internal/core/integrations/api"
)

// errBlockedAddress is returned by the dialer for an address a webhook may not reach.
var errBlockedAddress = errors.New("integrations: address is not allowed")

// Ranges that are not "global unicast" for our purposes but that netip does not flag by itself.
var blockedPrefixes = mustPrefixes(
	"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24",
	"203.0.113.0/24", "240.0.0.0/4", "2001:db8::/32", "100::/64",
	// IPv6 ranges that carry or translate to IPv4: NAT64 (64:ff9b::/96, 64:ff9b:1::/48), 6to4 (2002::/16),
	// Teredo (2001::/32), IPv4-compatible (::/96) and ORCHID/benchmarking space. A gateway on the path could
	// turn them into a private IPv4 address.
	"64:ff9b::/96", "64:ff9b:1::/48", "2002::/16", "2001::/32", "::/96", "2001:10::/28", "2001:20::/28", "2001:2::/48", "3fff::/20",
)

func mustPrefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(list))
	for _, s := range list {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}

// blockedIP says whether a webhook must not connect to ip: loopback, private, link-local (which holds the
// cloud metadata address 169.254.169.254), unspecified, multicast, carrier-grade NAT and documentation
// ranges. allowLocal (development) lets loopback through.
func blockedIP(ip netip.Addr, allowLocal bool) bool {
	ip = ip.Unmap()
	if allowLocal && ip.IsLoopback() {
		return false
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// newGuardedClient builds the HTTP client of the delivery job. The check that matters happens in the dialer's
// Control hook: it sees the address the connection really goes to, after DNS, so a name that resolves to a
// private address (or changes its answer between two lookups) is refused all the same. Redirects are not
// followed, proxies are not used, and time and header size are bounded.
func newGuardedClient(allowLocal bool) *http.Client {
	d := &net.Dialer{
		Timeout: 5 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return errBlockedAddress
			}
			ip, err := netip.ParseAddr(host)
			if err != nil || blockedIP(ip, allowLocal) {
				return errBlockedAddress
			}
			return nil
		},
	}
	tr := &http.Transport{
		Proxy:                  nil,
		DialContext:            d.DialContext,
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  10 * time.Second,
		MaxResponseHeaderBytes: 16 << 10,
		DisableKeepAlives:      true,
	}
	return &http.Client{
		Transport:     tr,
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// validateURL checks an endpoint URL when it is saved. The real defence against private addresses is the
// dialer (the name is resolved at send time); this refuses what is wrong on its face: not https, credentials in
// the URL, literal private addresses and names that mean "this machine".
func (s *Service) validateURL(raw string) error {
	bad := func(detail string) error {
		return api.ErrURLInvalid.WithDetail("%s", detail).WithField("url", "invalid", detail)
	}
	if len(raw) < 10 || len(raw) > api.MaxURLLen {
		return bad("Alamat harus 10 sampai 500 karakter.")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return bad("Alamat tidak bisa dibaca. Contoh: https://contoh.com/webhook.")
	}
	if u.User != nil {
		return bad("Alamat tidak boleh memuat nama pengguna atau kata sandi.")
	}
	host := strings.ToLower(u.Hostname())
	local := host == "localhost" || strings.HasSuffix(host, ".localhost")
	ip, ipErr := netip.ParseAddr(host)
	if ipErr == nil && ip.Unmap().IsLoopback() {
		local = true
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !(s.opt.AllowLocal && local) {
			return bad("Alamat harus memakai https.")
		}
	default:
		return bad("Alamat harus memakai https.")
	}
	if local {
		if !s.opt.AllowLocal {
			return bad("Alamat ke komputer ini tidak diizinkan.")
		}
		return nil
	}
	if ipErr == nil && blockedIP(ip, false) {
		return bad("Alamat jaringan ini tidak diizinkan.")
	}
	if ipErr != nil && (!strings.Contains(host, ".") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".local")) {
		return bad("Nama alamat harus berupa nama publik.")
	}
	return nil
}
