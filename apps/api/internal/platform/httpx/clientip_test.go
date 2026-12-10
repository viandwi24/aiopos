package httpx

import (
	"net/http"
	"testing"
)

func withHeader(r *http.Request, k, v string) *http.Request {
	r.Header.Set(k, v)
	return r
}

func TestClientIP(t *testing.T) {
	req := func(remote string, xff ...string) *http.Request {
		r, _ := http.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		for _, v := range xff {
			r.Header.Add("X-Forwarded-For", v)
		}
		return r
	}
	cases := []struct {
		name string
		r    *http.Request
		hops int
		hdr  string
		want string
	}{
		{"no proxy trusted: peer", req("10.0.0.1:5000", "1.2.3.4"), 0, "", "10.0.0.1"},
		{"one proxy: last entry", req("10.0.0.1:5000", "1.2.3.4"), 1, "", "1.2.3.4"},
		{"forged left side is ignored", req("10.0.0.1:5000", "6.6.6.6, 1.2.3.4"), 1, "", "1.2.3.4"},
		{"two proxies", req("10.0.0.1:5000", "1.2.3.4, 172.16.0.9"), 2, "", "1.2.3.4"},
		{"two headers count as one list", req("10.0.0.1:5000", "6.6.6.6", "1.2.3.4"), 1, "", "1.2.3.4"},
		{"header shorter than hops: peer", req("10.0.0.1:5000", "1.2.3.4"), 2, "", "10.0.0.1"},
		{"no header: peer", req("10.0.0.1:5000"), 1, "", "10.0.0.1"},
		{"garbage entry: peer", req("10.0.0.1:5000", "not-an-ip"), 1, "", "10.0.0.1"},
		{"edge header wins over a rewritten X-Forwarded-For", withHeader(req("10.0.0.1:5000", "172.70.1.1"), "CF-Connecting-IP", "1.2.3.4"), 1, "CF-Connecting-IP", "1.2.3.4"},
		{"edge header with garbage: falls back to the chain", withHeader(req("10.0.0.1:5000", "1.2.3.4"), "CF-Connecting-IP", "x"), 1, "CF-Connecting-IP", "1.2.3.4"},
		{"edge header missing: falls back to the peer", req("10.0.0.1:5000"), 0, "CF-Connecting-IP", "10.0.0.1"},
		{"edge header not configured: ignored", withHeader(req("10.0.0.1:5000"), "CF-Connecting-IP", "6.6.6.6"), 0, "", "10.0.0.1"},
		{"ipv6 normalised", req("[::1]:5000", "2001:DB8::1"), 1, "", "2001:db8::1"},
	}
	for _, c := range cases {
		if got := ClientIP(c.r, c.hdr, c.hops); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
