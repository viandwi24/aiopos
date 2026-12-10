package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"time"
)

// Image sizes: the full version is at most FullSide on its longer side, the thumbnail at most ThumbSide.
const (
	FullSide  = 1024
	ThumbSide = 256
	// MaxPixels refuses a decompression bomb: a small file that decodes to a huge bitmap.
	MaxPixels = 12_000_000
	// MaxConcurrentProcess caps how many images are decoded at once across all tenants; each decode can use hundreds of MB.
	MaxConcurrentProcess = 3
	// ProcessWait is how long an upload waits for a free slot before ErrBusy.
	ProcessWait = 3 * time.Second
)

// Content types the server keeps.
const (
	TypeJPEG = "image/jpeg"
	TypePNG  = "image/png"
)

var (
	// ErrNotImage: the bytes are not a JPEG or PNG (SVG, PDF, HTML and the like are all refused here).
	ErrNotImage = errors.New("storage: not a supported image")
	// ErrWebP: WebP is recognised but cannot be decoded without a dependency the project does not have.
	ErrWebP = errors.New("storage: webp is not supported")
	// ErrImageTooLarge: more pixels than MaxPixels.
	ErrImageTooLarge = errors.New("storage: image has too many pixels")
	// ErrBusy: every processing slot stayed taken for ProcessWait.
	ErrBusy = errors.New("storage: image processing is busy")

	slots = make(chan struct{}, MaxConcurrentProcess)
)

// Processed is an upload after checking and re-encoding: EXIF and every other metadata block are gone
// because the image is decoded and written again.
type Processed struct {
	ContentType string
	Full        []byte
	Thumb       []byte
	Width       int // of Full
	Height      int
	SHA256      string // of the original upload, hex
}

// Sniff names the content type from the first bytes only (never the file name or the declared type).
func Sniff(b []byte) (string, error) {
	switch {
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return TypeJPEG, nil
	case len(b) >= 8 && bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}):
		return TypePNG, nil
	case len(b) >= 12 && bytes.Equal(b[:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")):
		return "", ErrWebP
	}
	return "", ErrNotImage
}

// Process checks an upload and makes the two versions.
func Process(data []byte) (Processed, error) {
	ctype, err := Sniff(data)
	if err != nil {
		return Processed{}, err
	}
	t := time.NewTimer(ProcessWait)
	defer t.Stop()
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-t.C:
		return Processed{}, ErrBusy
	}
	return process(data, ctype)
}

func process(data []byte, ctype string) (Processed, error) {
	var err error
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Processed{}, fmt.Errorf("%w: %v", ErrNotImage, err)
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > MaxPixels/cfg.Height {
		return Processed{}, ErrImageTooLarge
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Processed{}, fmt.Errorf("%w: %v", ErrNotImage, err)
	}
	if ctype == TypeJPEG {
		img = orient(img, jpegOrientation(data))
	}
	full := fit(img, FullSide)
	thumb := fit(full, ThumbSide)
	out := Processed{ContentType: ctype, Width: full.Bounds().Dx(), Height: full.Bounds().Dy()}
	sum := sha256.Sum256(data)
	out.SHA256 = hex.EncodeToString(sum[:])
	if out.Full, err = encode(full, ctype); err != nil {
		return Processed{}, err
	}
	if out.Thumb, err = encode(thumb, ctype); err != nil {
		return Processed{}, err
	}
	return out, nil
}

func encode(img image.Image, ctype string) ([]byte, error) {
	var buf bytes.Buffer
	var err error
	if ctype == TypePNG {
		err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, img)
	} else {
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85})
	}
	if err != nil {
		return nil, fmt.Errorf("encode image: %w", err)
	}
	return buf.Bytes(), nil
}

// fit shrinks img so that its longer side is at most side, by averaging the source pixels under each
// target pixel (a box filter). An image already small enough is only copied into an opaque-safe NRGBA.
func fit(src image.Image, side int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= side && h <= side {
		return toNRGBA(src)
	}
	nw, nh := side, side
	if w >= h {
		nh = max(1, h*side/w)
	} else {
		nw = max(1, w*side/h)
	}
	s := toNRGBA(src)
	dst := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		y0, y1 := y*h/nh, max(y*h/nh+1, (y+1)*h/nh)
		for x := 0; x < nw; x++ {
			x0, x1 := x*w/nw, max(x*w/nw+1, (x+1)*w/nw)
			var r, g, bl, a, n uint64
			for yy := y0; yy < y1; yy++ {
				row := s.Pix[yy*s.Stride:]
				for xx := x0; xx < x1; xx++ {
					p := row[xx*4 : xx*4+4]
					al := uint64(p[3])
					// Average premultiplied so transparent pixels do not bleed their colour.
					r += uint64(p[0]) * al
					g += uint64(p[1]) * al
					bl += uint64(p[2]) * al
					a += al
					n++
				}
			}
			o := dst.PixOffset(x, y)
			if a > 0 {
				dst.Pix[o], dst.Pix[o+1], dst.Pix[o+2] = uint8(r/a), uint8(g/a), uint8(bl/a)
			}
			dst.Pix[o+3] = uint8(a / n)
		}
	}
	return dst
}

func toNRGBA(src image.Image) *image.NRGBA {
	if n, ok := src.(*image.NRGBA); ok && n.Rect.Min == (image.Point{}) {
		return n
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

// jpegOrientation reads the EXIF orientation (1..8) from the APP1 block; 1 when there is none.
func jpegOrientation(b []byte) int {
	i := 2
	for i+4 <= len(b) && b[i] == 0xFF {
		marker := b[i+1]
		if marker == 0xDA || marker == 0xD9 {
			return 1
		}
		size := int(binary.BigEndian.Uint16(b[i+2 : i+4]))
		if size < 2 || i+2+size > len(b) {
			return 1
		}
		if marker == 0xE1 && size >= 16 && string(b[i+4:i+10]) == "Exif\x00\x00" {
			return exifOrientation(b[i+10 : i+2+size])
		}
		i += 2 + size
	}
	return 1
}

func exifOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	off := int(bo.Uint32(t[4:8]))
	if off < 8 || off+2 > len(t) {
		return 1
	}
	n := int(bo.Uint16(t[off : off+2]))
	for k := 0; k < n; k++ {
		e := off + 2 + k*12
		if e+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[e:e+2]) == 0x0112 {
			if v := int(bo.Uint16(t[e+8 : e+10])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

// orient applies an EXIF orientation so the pixels are upright once the tag is gone.
func orient(src image.Image, o int) image.Image {
	if o <= 1 {
		return src
	}
	s := toNRGBA(src)
	w, h := s.Rect.Dx(), s.Rect.Dy()
	nw, nh := w, h
	if o >= 5 {
		nw, nh = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			copy(dst.Pix[dst.PixOffset(dx, dy):dst.PixOffset(dx, dy)+4], s.Pix[s.PixOffset(x, y):s.PixOffset(x, y)+4])
		}
	}
	return dst
}
