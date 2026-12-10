package http

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	platform "pos/api/internal/core/platform/api"
	purchasingapi "pos/api/internal/modules/purchasing/api"
)

func TestInvoiceFileHeadersNeverRenderAPDFInline(t *testing.T) {
	rec := httptest.NewRecorder()
	writeInvoiceFile(rec, platform.FileContent{ContentType: purchasingapi.TypePDF, Size: 12})
	h := rec.Header()
	if !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") || h.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(h.Get("Content-Security-Policy"), "sandbox") || h.Get("Content-Type") != "application/pdf" || h.Get("Content-Length") != "12" {
		t.Fatalf("pdf headers %v", h)
	}
	rec = httptest.NewRecorder()
	writeInvoiceFile(rec, platform.FileContent{ContentType: "image/jpeg"})
	if got := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "inline") {
		t.Fatalf("image disposition %q", got)
	}
}

func TestBodyLimitGivesTheInvoiceRouteRoomForAPDF(t *testing.T) {
	read := func(path string, n int) int {
		var got int
		h := bodyLimit(MaxBodyBytes, 0)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			got = len(b)
		}))
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(strings.Repeat("a", n)))
		h.ServeHTTP(httptest.NewRecorder(), req)
		return got
	}
	n := int(purchasingapi.MaxInvoicePDFBytes)
	if got := read("/v1/purchasing/invoice-scans", n); got != n {
		t.Fatalf("the invoice route read %d of %d bytes", got, n)
	}
	if got := read("/v1/orders", n); got >= n {
		t.Fatalf("another route read all %d bytes", got)
	}
}
