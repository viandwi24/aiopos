//go:build integration

package main

// PAR-01: photos, logo and storage over HTTP with real auth, real Postgres and a real directory as the store.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/catalog"
	"pos/api/internal/core/devices"
	"pos/api/internal/core/platform"
	"pos/api/internal/core/receipts"
	receiptsapi "pos/api/internal/core/receipts/api"
	"pos/api/internal/core/staff"
	coresync "pos/api/internal/core/sync"
	syncapi "pos/api/internal/core/sync/api"
	apihttp "pos/api/internal/http"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/db"
	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/storage"
	"pos/api/internal/platform/tenant"
)

const filesMaxBytes = 256 << 10

func newFilesWorld(t *testing.T) *authWorld {
	t.Helper()
	ctx := context.Background()
	w := &authWorld{d: dbtest.New(t), sender: &auth.CaptureSender{}, clk: &fakeClock{t: time.Now().UTC().Truncate(time.Second)}, biz: uuid.New(), other: uuid.New()}
	cat, err := dbtest.LoadCatalog(ctx, w.d.Owner)
	if err != nil {
		t.Fatal(err)
	}
	g := dbtest.NewGenerator(cat, nil)
	for _, b := range []uuid.UUID{w.biz, w.other} {
		if err := g.Seed(ctx, w.d.Owner, b); err != nil {
			t.Fatal(err)
		}
	}
	tok, hash := auth.NewDeviceToken()
	w.deviceToken = tok
	if _, err := w.d.Owner.Exec(ctx, `update devices set token_hash = $2 where business_id = $1`, w.biz, hash); err != nil {
		t.Fatal(err)
	}
	svc, err := auth.New(tenant.New(w.d.App), w.sender, nil, auth.Config{Secret: []byte(strings.Repeat("s", 32)), Argon: auth.TestArgon, Now: w.clk.Now})
	if err != nil {
		t.Fatal(err)
	}
	syncSvc := coresync.New(tenant.New(w.d.App), nil)
	registerSyncEntities(syncSvc)
	devSvc := devices.New(tenant.New(w.d.App), svc, syncSvc)
	st, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w.srv = httptest.NewServer(apihttp.New(apihttp.Deps{
		Log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		Auth:           svc,
		Catalog:        catalog.New(tenant.New(w.d.App)),
		Sync:           syncSvc,
		Staff:          staff.New(tenant.New(w.d.App)).WithArgon(auth.TestArgon),
		Settings:       platform.NewSettings(tenant.New(w.d.App)),
		Devices:        devSvc,
		Receipts:       receipts.New(tenant.New(w.d.App), receiptsapi.DefaultValidity, nil),
		Files:          platform.NewFiles(tenant.New(w.d.App), st, filesMaxBytes),
		UploadMaxBytes: filesMaxBytes,
		Idempotency:    &db.IdempotencyStore{Pool: w.d.App},
	}))
	t.Cleanup(w.srv.Close)
	return w
}

func photoJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 120, 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 60}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func logoPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 300, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 300; x++ {
			img.SetNRGBA(x, y, color.NRGBA{20, 80, 200, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// upload sends multipart like the admin web: file, kind and an optional id.
func upload(t *testing.T, b *browser, biz uuid.UUID, kind string, data []byte, fileName string) (*http.Response, map[string]any) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("kind", kind)
	fw, _ := mw.CreateFormFile("file", fileName)
	_, _ = fw.Write(data)
	_ = mw.Close()
	req, err := http.NewRequest("POST", b.w.srv.URL+"/v1/files", &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Business-Id", biz.String())
	req.Header.Set("X-CSRF-Token", b.csrf)
	resp, err := b.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp, out
}

func fetch(t *testing.T, b *browser, path string, hdr ...string) (*http.Response, []byte) {
	t.Helper()
	req, _ := http.NewRequest("GET", b.w.srv.URL+path, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := b.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp, raw
}

func TestFilesOverHTTP(t *testing.T) {
	w := newFilesWorld(t)
	ctx := context.Background()
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081111111111", "rahasia-owner"), "owner")
	manager := w.newBrowser(t)
	w.member(t, w.biz, manager.signUp("082222222222", "rahasia-manager"), "manager")
	cashier := w.newBrowser(t)
	w.member(t, w.biz, cashier.signUp("084444444444", "rahasia-kasir"), "cashier")
	stranger := w.newBrowser(t)
	w.member(t, w.other, stranger.signUp("083333333333", "rahasia-lain"), "owner")

	biz := w.biz.String()
	hdr := func(b *browser) []string {
		return []string{"X-Business-Id", biz, "X-CSRF-Token", b.csrf, "Idempotency-Key", uuid.NewString()}
	}
	pid := uuid.NewString()
	r, o := owner.send("POST", "/v1/products", `{"id":"`+pid+`","name":"Kopi Susu","price":18000}`, hdr(owner)...)
	owner.want(r, o, 201, "")
	if _, has := o["image_file_id"]; has && o["image_file_id"] != nil {
		t.Fatalf("a product without a photo carries image_file_id %v", o["image_file_id"])
	}

	t.Run("what is not a JPEG or PNG is refused, whatever its name says", func(t *testing.T) {
		svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"><rect/></svg>`)
		for name, c := range map[string]struct {
			data []byte
			file string
		}{
			"svg named png":  {svg, "logo.png"},
			"html named jpg": {[]byte("<html><script>alert(1)</script></html>"), "foto.jpg"},
			"text":           {[]byte("hello"), "foto.jpg"},
			"webp":           {[]byte("RIFF\x10\x00\x00\x00WEBPVP8 \x04\x00\x00\x00abcd"), "foto.webp"},
			"empty":          {nil, "foto.jpg"},
		} {
			r, o := upload(t, owner, w.biz, "product_image", c.data, c.file)
			if r.StatusCode != 422 || o["code"] != "validation_failed" {
				t.Errorf("%s: %d %v", name, r.StatusCode, o)
			}
		}
		if n := countRows(t, w, `select count(*) from files where storage_key like '`+biz+`/%'`); n != 0 {
			t.Fatalf("%d files rows after refused uploads", n)
		}
	})

	t.Run("a file over the limit is refused", func(t *testing.T) {
		r, o := upload(t, owner, w.biz, "product_image", bytes.Repeat([]byte{0xFF, 0xD8, 0xFF}, filesMaxBytes), "big.jpg")
		if r.StatusCode != 413 || o["code"] != "payload_too_large" {
			t.Fatalf("%d %v", r.StatusCode, o)
		}
	})

	t.Run("who may upload what", func(t *testing.T) {
		img := photoJPEG(t, 300, 200)
		if r, o := upload(t, cashier, w.biz, "product_image", img, "a.jpg"); r.StatusCode != 403 {
			t.Fatalf("cashier: %d %v", r.StatusCode, o)
		}
		if r, o := upload(t, manager, w.biz, "logo", img, "a.jpg"); r.StatusCode != 403 {
			t.Fatalf("a manager has catalog.manage but not settings.manage, so no logo: %d %v", r.StatusCode, o)
		}
		if r, o := upload(t, manager, w.biz, "product_image", img, "a.jpg"); r.StatusCode != 201 {
			t.Fatalf("manager photo: %d %v", r.StatusCode, o)
		}
		if r, o := upload(t, owner, w.biz, "avatar", img, "a.jpg"); r.StatusCode != 422 {
			t.Fatalf("unknown kind: %d %v", r.StatusCode, o)
		}
	})

	var fileID string
	t.Run("a photo is shrunk, stripped and served to the admin and the tablet", func(t *testing.T) {
		r, o := upload(t, owner, w.biz, "product_image", photoJPEG(t, 2400, 1800), "IMG_0001.JPG")
		owner.want(r, o, 201, "")
		fileID, _ = o["id"].(string)
		if o["content_type"] != "image/jpeg" || o["width"] != float64(1024) || o["height"] != float64(768) {
			t.Fatalf("file %v", o)
		}
		var key string
		if err := w.d.Owner.QueryRow(ctx, `select storage_key from files where id = $1`, fileID).Scan(&key); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(key, "IMG") || !strings.HasPrefix(key, biz+"/") {
			t.Fatalf("storage key %q must be random and below the business", key)
		}

		resp, thumb := fetch(t, owner, "/v1/files/"+fileID+"/thumb", "X-Business-Id", biz)
		if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/jpeg" {
			t.Fatalf("thumb: %d %v", resp.StatusCode, resp.Header)
		}
		if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "private") || !strings.Contains(cc, "immutable") {
			t.Fatalf("Cache-Control %q", cc)
		}
		if resp.Header.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "inline") {
			t.Fatalf("headers %v", resp.Header)
		}
		img, _, err := image.Decode(bytes.NewReader(thumb))
		if err != nil || img.Bounds().Dx() != 256 || img.Bounds().Dy() != 192 {
			t.Fatalf("thumb %v %v", img, err)
		}
		resp, full := fetch(t, owner, "/v1/files/"+fileID, "X-Business-Id", biz)
		cfg, _, err := image.DecodeConfig(bytes.NewReader(full))
		if resp.StatusCode != 200 || err != nil || cfg.Width != 1024 {
			t.Fatalf("full: %d %v %v", resp.StatusCode, cfg, err)
		}
		// The tablet reads with its device token.
		resp, _ = fetch(t, w.newBrowser(t), "/v1/files/"+fileID+"/thumb", "Authorization", "Bearer "+w.deviceToken, "X-Business-Id", biz)
		if resp.StatusCode != 200 {
			t.Fatalf("device read: %d", resp.StatusCode)
		}
	})

	t.Run("another business cannot read it or attach it", func(t *testing.T) {
		resp, _ := fetch(t, stranger, "/v1/files/"+fileID+"/thumb", "X-Business-Id", w.other.String())
		if resp.StatusCode != 404 {
			t.Fatalf("read by another business: %d", resp.StatusCode)
		}
		resp, _ = fetch(t, stranger, "/v1/files/"+fileID, "X-Business-Id", w.other.String())
		if resp.StatusCode != 404 {
			t.Fatalf("full read by another business: %d", resp.StatusCode)
		}
		otherPid := uuid.NewString()
		r, o := stranger.send("POST", "/v1/products", `{"id":"`+otherPid+`","name":"Teh","price":5000}`, hdr(stranger)[0], w.other.String(), "X-CSRF-Token", stranger.csrf, "Idempotency-Key", uuid.NewString())
		stranger.want(r, o, 201, "")
		r, o = stranger.send("PATCH", "/v1/products/"+otherPid, `{"image_file_id":"`+fileID+`"}`, "X-Business-Id", w.other.String(), "X-CSRF-Token", stranger.csrf)
		stranger.want(r, o, 422, "validation_failed")
		if resp, _ := fetch(t, cashier, "/v1/storage/usage", "X-Business-Id", biz); resp.StatusCode != 403 {
			t.Fatalf("usage for a cashier: %d", resp.StatusCode)
		}
	})

	t.Run("the photo reaches the product, the sync pull and is replaced by a new one", func(t *testing.T) {
		r, o := owner.send("PATCH", "/v1/products/"+pid, `{"image_file_id":"`+fileID+`"}`, hdr(owner)...)
		owner.want(r, o, 200, "")
		if o["image_file_id"] != fileID {
			t.Fatalf("product %v", o)
		}
		_, pulled := tabletPull(t, w, 0)
		var found map[string]any
		for _, c := range pulled {
			if c["entity"] == "product" && c["entity_id"] == pid {
				found, _ = c["data"].(map[string]any)
			}
		}
		if found == nil || found["image_file_id"] != fileID {
			t.Fatalf("the tablet's product %v lacks the photo", found)
		}

		// A logo is not a product photo.
		r, o = upload(t, owner, w.biz, "logo", logoPNG(t), "logo.png")
		owner.want(r, o, 201, "")
		logoID := o["id"].(string)
		r, o = owner.send("PATCH", "/v1/products/"+pid, `{"image_file_id":"`+logoID+`"}`, hdr(owner)...)
		owner.want(r, o, 422, "validation_failed")

		// A second photo replaces the first, which stops counting.
		r, o = upload(t, owner, w.biz, "product_image", photoJPEG(t, 500, 500), "b.jpg")
		owner.want(r, o, 201, "")
		second := o["id"].(string)
		r, o = owner.send("PATCH", "/v1/products/"+pid, `{"image_file_id":"`+second+`"}`, hdr(owner)...)
		owner.want(r, o, 200, "")
		if archived := countRows(t, w, `select count(*) from files where id = '`+fileID+`' and archived_at is not null`); archived != 1 {
			t.Fatal("the replaced photo was not archived")
		}
		if resp, _ := fetch(t, owner, "/v1/files/"+fileID+"/thumb", "X-Business-Id", biz); resp.StatusCode != 404 {
			t.Fatalf("an archived file is still served: %d", resp.StatusCode)
		}
		// Removing the photo works with null; the product then looks as before.
		r, o = owner.send("PATCH", "/v1/products/"+pid, `{"image_file_id":null}`, hdr(owner)...)
		owner.want(r, o, 200, "")
		if o["image_file_id"] != nil {
			t.Fatalf("photo not removed: %v", o)
		}
		_, pulled = tabletPull(t, w, 0)
		for _, c := range pulled {
			if c["entity"] == "product" && c["entity_id"] == pid {
				if d, _ := c["data"].(map[string]any); d["image_file_id"] != nil || d["name"] != "Kopi Susu" {
					t.Fatalf("product without a photo %v", d)
				}
			}
		}
	})

	t.Run("the logo is attached, synced to the tablet and removed", func(t *testing.T) {
		r, o := upload(t, owner, w.biz, "logo", logoPNG(t), "logo.png")
		owner.want(r, o, 201, "")
		if o["content_type"] != "image/png" {
			t.Fatalf("logo %v", o)
		}
		logoID := o["id"].(string)
		r, o = owner.send("PUT", "/v1/settings/logo", `{"file_id":"`+logoID+`"}`, hdr(owner)...)
		owner.want(r, o, 200, "")
		if o["logo_file_id"] != logoID {
			t.Fatalf("settings %v", o)
		}
		_, pulled := tabletPull(t, w, 0)
		var receipt map[string]any
		for _, c := range pulled {
			if c["entity"] == "settings" {
				d, _ := c["data"].(map[string]any)
				receipt, _ = d["receipt"].(map[string]any)
			}
		}
		if receipt == nil || receipt["logo_file_id"] != logoID {
			t.Fatalf("the tablet's receipt settings %v lack the logo", receipt)
		}
		if n := countRows(t, w, `select count(*) from audit_log where business_id = '`+biz+`' and action = 'settings.updated' and data::text like '%logo_file_id%'`); n != 1 {
			t.Fatalf("%d audit rows for the logo", n)
		}
		if r, o := manager.send("PUT", "/v1/settings/logo", `{"file_id":null}`, hdr(manager)...); r.StatusCode != 403 {
			t.Fatalf("manager set the logo: %d %v", r.StatusCode, o)
		}
		r, o = owner.send("PUT", "/v1/settings/logo", `{"file_id":"`+uuid.NewString()+`"}`, hdr(owner)...)
		owner.want(r, o, 422, "validation_failed")
		r, o = owner.send("PUT", "/v1/settings/logo", `{"file_id":null}`, hdr(owner)...)
		owner.want(r, o, 200, "")
		if o["logo_file_id"] != nil {
			t.Fatalf("logo not removed: %v", o)
		}
		if resp, _ := fetch(t, owner, "/v1/files/"+logoID, "X-Business-Id", biz); resp.StatusCode != 404 {
			t.Fatalf("the removed logo is still served: %d", resp.StatusCode)
		}
	})

	t.Run("usage counts what is in use and the quota refuses the rest", func(t *testing.T) {
		resp, raw := fetch(t, owner, "/v1/storage/usage", "X-Business-Id", biz)
		var u map[string]float64
		_ = json.Unmarshal(raw, &u)
		if resp.StatusCode != 200 || u["quota_bytes"] != 524288000 || u["max_upload_bytes"] != filesMaxBytes {
			t.Fatalf("usage %d %s", resp.StatusCode, raw)
		}
		var want int64
		_ = w.d.Owner.QueryRow(ctx, `select coalesce(sum(bytes + thumb_bytes), 0) from files where business_id = $1`, w.biz).Scan(&want) // archived files count: their bytes stay in storage
		if int64(u["used_bytes"]) != want || want == 0 || u["file_count"] < 1 {
			t.Fatalf("used %v, want %d", u, want)
		}
		if _, err := w.d.Owner.Exec(ctx, `update business_settings set storage_quota_bytes = $2 where business_id = $1`, w.biz, want+10); err != nil {
			t.Fatal(err)
		}
		r, o := upload(t, owner, w.biz, "product_image", photoJPEG(t, 300, 300), "c.jpg")
		if r.StatusCode != 409 || o["code"] != "storage_quota_exceeded" {
			t.Fatalf("over quota: %d %v", r.StatusCode, o)
		}
		if n := countRows(t, w, fmt.Sprintf(`select count(*) from files where business_id = '%s'`, biz)); n < 3 {
			t.Fatalf("rows %d", n)
		}
	})
}

func countRows(t *testing.T, w *authWorld, q string) (n int) {
	t.Helper()
	if err := w.d.Owner.QueryRow(context.Background(), q).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func tabletPull(t *testing.T, w *authWorld, cursor int64) (int64, []map[string]any) {
	t.Helper()
	b := w.newBrowser(t)
	r, o := b.send("GET", fmt.Sprintf("/v1/sync/pull?cursor=%d", cursor), "", "Authorization", "Bearer "+w.deviceToken, "X-Business-Id", w.biz.String())
	b.want(r, o, 200, "")
	var out []map[string]any
	for _, c := range o["changes"].([]any) {
		out = append(out, c.(map[string]any))
	}
	return int64(o["cursor"].(float64)), out
}

// The public receipt knows the business and its logo from the token alone (PAR-01); nothing is served for a
// business without one.
func TestReceiptCarriesTheLogoOfItsOwnBusiness(t *testing.T) {
	w := newBareSalesWorld(t)
	ctx := context.Background()
	s := w.a.sale()
	want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Applied, "")
	token := newReceiptToken()
	want(t, w.pushLink(t, w.a, w.a.cashier, uuid.New(), linkBody(s.id(), token)), syncapi.Applied, "")
	svc := receipts.New(tenant.New(w.d.App), 0, nil)

	rc, err := svc.Public(ctx, token)
	if err != nil || rc.LogoFileID != nil || rc.BusinessID != w.a.biz {
		t.Fatalf("before a logo: %+v %v", rc, err)
	}
	logo := uuid.New()
	w.exec(t, w.a.biz, `insert into files (id, business_id, kind, storage_key, thumb_key, content_type, bytes, thumb_bytes, width, height, sha256)
		values ($1, $2, 'logo', 'k', 'k.t', 'image/png', 10, 5, 10, 10, repeat('0', 64))`, logo, w.a.biz)
	w.exec(t, w.a.biz, `update business_settings set logo_file_id = $2 where business_id = $1`, w.a.biz, logo)
	rc, err = svc.Public(ctx, token)
	if err != nil || rc.LogoFileID == nil || *rc.LogoFileID != logo {
		t.Fatalf("with a logo: %+v %v", rc, err)
	}
	// A product photo cannot be the logo, and a file of another business cannot be either.
	photo := uuid.New()
	w.exec(t, w.a.biz, `insert into files (id, business_id, kind, storage_key, thumb_key, content_type, bytes, thumb_bytes, width, height, sha256)
		values ($1, $2, 'product_image', 'p', 'p.t', 'image/png', 10, 5, 10, 10, repeat('0', 64))`, photo, w.a.biz)
	if _, err := w.d.Owner.Exec(ctx, `update business_settings set logo_file_id = $2 where business_id = $1`, w.a.biz, photo); err == nil {
		t.Fatal("a product photo became the logo")
	}
}
