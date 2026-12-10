package storage

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func testJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x % 256), uint8(y % 256), 90, 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func testPNG(t *testing.T, w, h int, a uint8) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{200, 30, 30, a})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestSniffReadsBytesNotNames(t *testing.T) {
	if c, err := Sniff(testJPEG(t, 4, 4)); err != nil || c != TypeJPEG {
		t.Fatalf("jpeg: %q %v", c, err)
	}
	if c, err := Sniff(testPNG(t, 4, 4, 255)); err != nil || c != TypePNG {
		t.Fatalf("png: %q %v", c, err)
	}
	if _, err := Sniff([]byte("RIFF\x00\x00\x00\x00WEBPVP8 ")); err != ErrWebP {
		t.Fatalf("webp: %v", err)
	}
	for name, b := range map[string][]byte{
		"svg":  []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"html": []byte("<html><body>x</body></html>"),
		"pdf":  []byte("%PDF-1.7 ..."),
		"text": []byte("foto.jpg"),
		"zip":  []byte("PK\x03\x04"),
		"":     nil,
	} {
		if _, err := Sniff(b); err != ErrNotImage {
			t.Errorf("%s: %v, want ErrNotImage", name, err)
		}
	}
}

func TestProcessShrinksAndKeepsAspect(t *testing.T) {
	p, err := Process(testJPEG(t, 3000, 1500))
	if err != nil {
		t.Fatal(err)
	}
	full, _, err := image.Decode(bytes.NewReader(p.Full))
	if err != nil {
		t.Fatal(err)
	}
	thumb, _, err := image.Decode(bytes.NewReader(p.Thumb))
	if err != nil {
		t.Fatal(err)
	}
	if full.Bounds().Dx() != 1024 || full.Bounds().Dy() != 512 || p.Width != 1024 || p.Height != 512 {
		t.Fatalf("full %v (%dx%d)", full.Bounds(), p.Width, p.Height)
	}
	if thumb.Bounds().Dx() != 256 || thumb.Bounds().Dy() != 128 {
		t.Fatalf("thumb %v", thumb.Bounds())
	}
	if p.ContentType != TypeJPEG || len(p.SHA256) != 64 {
		t.Fatalf("%+v", p)
	}
	// A small image is not blown up.
	p, err = Process(testJPEG(t, 100, 80))
	if err != nil || p.Width != 100 || p.Height != 80 {
		t.Fatalf("small: %+v %v", p, err)
	}
}

func TestProcessKeepsPNGAlpha(t *testing.T) {
	p, err := Process(testPNG(t, 600, 300, 0))
	if err != nil || p.ContentType != TypePNG {
		t.Fatalf("%v %v", p.ContentType, err)
	}
	img, err := png.Decode(bytes.NewReader(p.Thumb))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, a := img.At(10, 10).RGBA(); a != 0 {
		t.Fatalf("a transparent logo lost its transparency: alpha %d", a)
	}
}

func TestProcessDropsEXIFAndAppliesOrientation(t *testing.T) {
	src := testJPEG(t, 40, 20)
	// Insert an APP1 Exif block with orientation 6 (rotate 90 clockwise) and a marker string after the SOI.
	exif := []byte("Exif\x00\x00MM\x00\x2A\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00SECRET-GPS")
	app1 := append([]byte{0xFF, 0xE1, byte((len(exif) + 2) >> 8), byte(len(exif) + 2)}, exif...)
	withExif := append(append([]byte{0xFF, 0xD8}, app1...), src[2:]...)
	if o := jpegOrientation(withExif); o != 6 {
		t.Fatalf("orientation = %d, want 6", o)
	}
	p, err := Process(withExif)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(p.Full, []byte("Exif")) || bytes.Contains(p.Full, []byte("SECRET-GPS")) {
		t.Fatal("metadata survived re-encoding")
	}
	if p.Width != 20 || p.Height != 40 {
		t.Fatalf("a 40x20 photo with orientation 6 must come out 20x40, got %dx%d", p.Width, p.Height)
	}
}

func TestProcessRefusesBombsAndGarbage(t *testing.T) {
	// A PNG header that claims 10000x10000 pixels.
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, 1, 1)))
	big := b.Bytes()
	copy(big[16:20], []byte{0, 0, 0x27, 0x10})
	copy(big[20:24], []byte{0, 0, 0x27, 0x10})
	if _, err := Process(big); err == nil {
		t.Fatal("a 100 megapixel claim was accepted")
	}
	if _, err := Process(append([]byte{0xFF, 0xD8, 0xFF}, bytes.Repeat([]byte{1}, 50)...)); err == nil {
		t.Fatal("a truncated jpeg was accepted")
	}
}

func TestLocalPutOpenDeleteAndKeys(t *testing.T) {
	l, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	biz := uuid.New()
	key, err := NewKey(biz)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(key, biz.String()+"/") || !validKey(key) || !validKey(ThumbKey(key)) {
		t.Fatalf("key %q", key)
	}
	if err := l.Put(ctx, key, []byte("abc"), TypePNG); err != nil {
		t.Fatal(err)
	}
	r, err := l.Open(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(r)
	r.Close()
	if string(got) != "abc" {
		t.Fatalf("read %q", got)
	}
	if err := l.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Open(ctx, key); err != ErrNotFound {
		t.Fatalf("after delete: %v", err)
	}
	if err := l.Delete(ctx, key); err != nil {
		t.Fatalf("deleting a missing object: %v", err)
	}
	for _, bad := range []string{"../etc/passwd", biz.String() + "/../../x", "x/y", biz.String() + "/" + strings.Repeat("g", 32), "/abs/path", ""} {
		if err := l.Put(ctx, bad, []byte("x"), TypePNG); err != ErrBadKey {
			t.Errorf("Put(%q) = %v, want ErrBadKey", bad, err)
		}
		if _, err := l.Open(ctx, bad); err != ErrBadKey {
			t.Errorf("Open(%q) = %v, want ErrBadKey", bad, err)
		}
	}
}

func TestNoneRefuses(t *testing.T) {
	s, err := Open(Config{Driver: DriverNone})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put(context.Background(), "k", nil, ""); err != ErrDisabled {
		t.Fatalf("%v", err)
	}
	if _, err := Open(Config{Driver: "ftp"}); err == nil {
		t.Fatal("unknown driver accepted")
	}
}

func TestS3SignsRequests(t *testing.T) {
	var gotPath, gotAuth, gotHash string
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotHash = r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("X-Amz-Content-Sha256")
		gotBody, _ = io.ReadAll(r.Body)
		if r.Method == http.MethodGet && !strings.HasSuffix(r.URL.Path, "missing") {
			_, _ = w.Write([]byte("bytes"))
			return
		}
		if strings.HasSuffix(r.URL.Path, "missing") {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	s, err := NewS3(S3Config{Endpoint: srv.URL, Region: "us-east-1", Bucket: "pos", AccessKey: "AKIDEXAMPLE", SecretKey: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Date(2026, 12, 10, 1, 2, 3, 0, time.UTC) }
	key, _ := NewKey(uuid.New())
	if err := s.Put(context.Background(), key, []byte("hello"), TypeJPEG); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/pos/"+key || string(gotBody) != "hello" || len(gotHash) != 64 {
		t.Fatalf("path %q body %q hash %q", gotPath, gotBody, gotHash)
	}
	if !strings.HasPrefix(gotAuth, "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20261210/us-east-1/s3/aws4_request, SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature=") {
		t.Fatalf("authorization %q", gotAuth)
	}
	r, err := s.Open(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(r); string(b) != "bytes" {
		t.Fatalf("%q", b)
	}
	r.Close()
	if _, err := NewS3(S3Config{Endpoint: "not a url"}); err == nil {
		t.Fatal("bad endpoint accepted")
	}
}

func TestProcessIsBoundedAndRefusesHugeImages(t *testing.T) {
	// 4000x4000 = 16M pixels is over MaxPixels.
	if _, err := Process(testPNG(t, 4000, 4000, 255)); err != ErrImageTooLarge {
		t.Fatalf("huge image: %v", err)
	}
	// Take every slot: the next call waits ProcessWait and answers ErrBusy.
	for i := 0; i < MaxConcurrentProcess; i++ {
		slots <- struct{}{}
	}
	start := time.Now()
	_, err := Process(testJPEG(t, 32, 32))
	for i := 0; i < MaxConcurrentProcess; i++ {
		<-slots
	}
	if err != ErrBusy || time.Since(start) < ProcessWait-100*time.Millisecond {
		t.Fatalf("busy: %v after %v", err, time.Since(start))
	}
	if _, err := Process(testJPEG(t, 32, 32)); err != nil {
		t.Fatalf("after release: %v", err)
	}
}
