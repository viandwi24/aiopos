package httpx

import (
	"net"
	"net/http"
	"strings"
)

// ClientIP is the address of the caller, for counters that must not be shared by everybody behind
// one proxy (pairing attempts per address).
//
// hops is how many reverse proxies stand in front of the server and append to X-Forwarded-For
// (Traefik: 1; Cloudflare then Traefik: 2). The address is the hops-th entry from the right: those
// are written by our own proxies, while everything to the left can be forged by the caller. With
// hops 0, or a header shorter than hops (a request that bypassed the proxy), the TCP peer is used.
// Setting hops higher than the real number lets a caller choose its own address, so when unsure
// use the smaller number.
//
// header names a header that the outermost proxy sets to the caller's address and overwrites on
// every request (Cloudflare: CF-Connecting-IP). When it holds an IP it wins over X-Forwarded-For,
// which a chain like Cloudflare then Traefik may rewrite to the edge address. Use it only when the
// origin cannot be reached except through that proxy: otherwise a caller sets the header itself.
func ClientIP(r *http.Request, header string, hops int) string {
	peer := r.RemoteAddr
	if h, _, err := net.SplitHostPort(peer); err == nil {
		peer = h
	}
	if header != "" {
		if ip := net.ParseIP(strings.TrimSpace(r.Header.Get(header))); ip != nil {
			return ip.String()
		}
	}
	if hops <= 0 {
		return peer
	}
	var parts []string
	for _, v := range r.Header.Values("X-Forwarded-For") {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				parts = append(parts, p)
			}
		}
	}
	if len(parts) < hops {
		return peer
	}
	if ip := net.ParseIP(parts[len(parts)-hops]); ip != nil {
		return ip.String()
	}
	return peer
}
