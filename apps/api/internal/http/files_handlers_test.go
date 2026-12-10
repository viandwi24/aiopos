package http_test

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	platform "pos/api/internal/core/platform/api"
	receipts "pos/api/internal/core/receipts/api"
	apihttp "pos/api/internal/http"
)

type logoReceipts struct {
	receipts.Service // the review methods are not exercised here
	logo             *uuid.UUID
}

func (l logoReceipts) Public(_ context.Context, token string) (receipts.Receipt, error) {
	if token != goodToken {
		return receipts.Receipt{}, receipts.ErrNotFound
	}
	return receipts.Receipt{BusinessName: "Kopi", Number: "K-1", Status: "paid", ClosedAt: time.Now(), TimeZone: "Asia/Jakarta",
		ShowLogo: true, BusinessID: uuid.MustParse("11111111-1111-1111-1111-111111111111"), LogoFileID: l.logo,
		Lines: []receipts.Line{}, Payments: []receipts.Payment{}}, nil
}

// fakeFiles records what the receipt handler asked for and serves a tiny body.
type fakeFiles struct {
	platform.Files
	gotBiz, gotID uuid.UUID
	gotThumb      bool
}

func (f *fakeFiles) Open(_ context.Context, biz, id uuid.UUID, thumb bool) (platform.FileContent, error) {
	f.gotBiz, f.gotID, f.gotThumb = biz, id, thumb
	return platform.FileContent{Body: io.NopCloser(strings.NewReader("PNGDATA")), ContentType: "image/png", Size: 7}, nil
}

func TestPublicReceiptLogo(t *testing.T) {
	id := uuid.New()
	files := &fakeFiles{}
	s := newServer(t, apihttp.Deps{Receipts: logoReceipts{logo: &id}, Files: files})

	resp, body := do(t, "GET", s.URL+"/v1/public/receipts/"+goodToken+"/logo", "")
	if resp.StatusCode != 200 || string(body) != "PNGDATA" || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("logo: %d %v %q", resp.StatusCode, resp.Header, body)
	}
	if files.gotBiz.String() != "11111111-1111-1111-1111-111111111111" || files.gotID != id || !files.gotThumb {
		t.Fatalf("opened %v %v thumb=%v: the logo of the receipt's own business, as a thumbnail", files.gotBiz, files.gotID, files.gotThumb)
	}
	if h := resp.Header; h.Get("Cache-Control") != "no-store" || h.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(h.Get("Content-Disposition"), "inline") {
		t.Fatalf("headers %v", h)
	}

	// The page tells the browser where the logo is.
	_, page := do(t, "GET", s.URL+"/v1/public/receipts/"+goodToken, "")
	if !strings.Contains(string(page), `"logo_url":"/v1/public/receipts/`+goodToken+`/logo"`) {
		t.Fatalf("no logo_url in %s", page)
	}

	// An unknown token is the receipt's own 404, never a logo.
	resp, body = do(t, "GET", s.URL+"/v1/public/receipts/CCCCCCCCCCCCCCCCCCCCCC/logo", "")
	if resp.StatusCode != 404 || problem(t, resp, body).Code != "receipt_not_found" {
		t.Fatalf("unknown token: %d %s", resp.StatusCode, body)
	}
}

func TestPublicReceiptWithoutLogo(t *testing.T) {
	s := newServer(t, apihttp.Deps{Receipts: logoReceipts{}, Files: &fakeFiles{}})
	resp, body := do(t, "GET", s.URL+"/v1/public/receipts/"+goodToken+"/logo", "")
	if resp.StatusCode != 404 || problem(t, resp, body).Code != "not_found" {
		t.Fatalf("no logo: %d %s", resp.StatusCode, body)
	}
	_, page := do(t, "GET", s.URL+"/v1/public/receipts/"+goodToken, "")
	if strings.Contains(string(page), `/logo"`) {
		t.Fatalf("logo_url without a logo: %s", page)
	}
}

// Only POST /v1/files may carry a body above the default limit.
func TestUploadBodyLimit(t *testing.T) {
	const upload = 3 << 20
	s := newServer(t, apihttp.Deps{Files: &fakeFiles{}, UploadMaxBytes: upload})
	big := func(path string, size int) int {
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		fw, _ := w.CreateFormFile("file", "x.png")
		_, _ = fw.Write(bytes.Repeat([]byte{1}, size))
		_ = w.Close()
		req := httptest.NewRequest("POST", s.URL+path, &b)
		req.RequestURI = ""
		req.Header.Set("Content-Type", w.FormDataContentType())
		resp, err := nethttp.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	if got := big("/v1/files", 2<<20+1000); got == 413 {
		t.Fatal("an upload just over the default limit was refused before the route ran")
	}
	if got := big("/v1/files", upload+200<<10); got != 413 {
		t.Fatalf("an upload over the raised limit: %d, want 413", got)
	}
	if got := big("/v1/products/imports", 2<<20+1000); got != 413 {
		t.Fatalf("another route kept the default limit: %d, want 413", got)
	}
}
