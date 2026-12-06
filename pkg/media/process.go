package media

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"net/http"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registers the WebP decoder
)

// Picture is an upload written again: only its pixels, as JPEG or PNG.
type Picture struct {
	Data          []byte
	Ext, Type     string
	Width, Height int
}

// jpegQualities are tried in turn until the file is at most TargetSize.
var jpegQualities = []int{85, 75, 65}

// Process takes a JPEG, PNG or WebP picture by its content (not its name), turns it upright as
// its camera noted, scales it to at most MaxSide px on the long side and writes it again: JPEG,
// or PNG when a pixel is not opaque. Nothing of the original file but the pixels is kept.
func Process(data []byte) (Picture, error) {
	if len(data) > MaxUpload {
		return Picture{}, ErrTooLarge
	}
	switch http.DetectContentType(data) {
	case "image/jpeg", "image/png", "image/webp":
	default:
		return Picture{}, ErrNotImage
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Picture{}, ErrNotImage
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return Picture{}, ErrNotImage
	}
	if err := checkBudget(cfg, data); err != nil {
		return Picture{}, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Picture{}, ErrNotImage
	}

	img = scale(img)
	img = orient(img, exifOrientation(data))
	b := img.Bounds()
	pic := Picture{Width: b.Dx(), Height: b.Dy()}
	if opaque(img) {
		for _, q := range jpegQualities {
			var buf bytes.Buffer
			if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
				return Picture{}, err
			}
			pic.Data = buf.Bytes()
			if len(pic.Data) <= TargetSize {
				break
			}
		}
		pic.Ext, pic.Type = "jpg", "image/jpeg"
		return pic, nil
	}
	// a PNG has no quality to lower: a large one is made smaller instead
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	for i := 0; ; i++ {
		var buf bytes.Buffer
		if err := enc.Encode(&buf, img); err != nil {
			return Picture{}, err
		}
		pic.Data = buf.Bytes()
		b := img.Bounds()
		if len(pic.Data) <= maxPNG || i == 3 || b.Dx() < 64 || b.Dy() < 64 {
			pic.Width, pic.Height = b.Dx(), b.Dy()
			break
		}
		img = resize(img, b.Dx()*7/10, b.Dy()*7/10)
	}
	pic.Ext, pic.Type = "png", "image/png"
	return pic, nil
}

// maxPNG is the size above which a PNG is scaled down (a backup restores files up to 10 MB).
const maxPNG = 4 * TargetSize

// scale makes the long side at most MaxSide.
func scale(img image.Image) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= MaxSide && h <= MaxSide {
		return img
	}
	if w >= h {
		h = max(1, h*MaxSide/w)
		w = MaxSide
	} else {
		w = max(1, w*MaxSide/h)
		h = MaxSide
	}
	return resize(img, w, h)
}

// resize scales img to w×h within little memory: halving while it is over four times the size,
// then Catmull-Rom from exactly twice the size, a band of rows at a time.
func resize(img image.Image, w, h int) image.Image {
	b := img.Bounds()
	for b.Dx() >= 4*w && b.Dy() >= 4*h {
		half := image.NewRGBA(image.Rect(0, 0, b.Dx()/2, b.Dy()/2))
		xdraw.ApproxBiLinear.Scale(half, half.Bounds(), img, b, xdraw.Src, nil)
		img, b = half, half.Bounds()
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	twice := image.Rect(0, 0, 2*w, 2*h)
	// one buffer and one scaler for every band of the full height
	full := 2 * (bandRows + 2*bandMargin)
	pix := make([]uint8, 2*w*4*full)
	scaler := xdraw.CatmullRom.NewScaler(w, full/2, 2*w, full)
	for y0 := 0; y0 < h; y0 += bandRows {
		y1 := min(y0+bandRows, h)
		// the band with the margin the kernel reaches into, at twice the size
		m0, m1 := max(0, y0-bandMargin), min(h, y1+bandMargin)
		band := &image.RGBA{Pix: pix[:2*w*4*2*(m1-m0)], Stride: 2 * w * 4, Rect: image.Rect(0, 2*m0, 2*w, 2*m1)}
		xdraw.ApproxBiLinear.Scale(band, twice, img, b, xdraw.Src, nil)
		out := dst.SubImage(image.Rect(0, y0, w, y1)).(*image.RGBA)
		scaler.Scale(out, image.Rect(0, m0, w, m1), band, band.Bounds(), xdraw.Src, nil)
	}
	return dst
}

// bandRows and bandMargin are the rows resize makes at once and the rows around them it reads
// (Catmull-Rom halving reaches 4 source rows, 2 of these).
const (
	bandRows   = 64
	bandMargin = 4
)

// MaxDecoded is the memory decoding one picture may take (see decodedSize).
const MaxDecoded = 100 << 20

// checkBudget refuses a picture whose header promises more pixels, or more memory to decode,
// than allowed.
func checkBudget(cfg image.Config, data []byte) error {
	px := int64(cfg.Width) * int64(cfg.Height)
	if px > MaxPixels {
		return ErrTooManyPx
	}
	if size := decodedSize(cfg, data); size > MaxDecoded {
		return tooManyPx{mp: max(1, px*MaxDecoded/size>>20)}
	}
	return nil
}

// tooManyPx is ErrTooManyPx for a kind of picture that takes more memory per pixel.
type tooManyPx struct{ mp int64 }

func (e tooManyPx) Error() string {
	return fmt.Sprintf("picture too large: at most %d megapixels for this kind of picture; make it smaller", e.mp)
}

func (e tooManyPx) Is(target error) bool { return target == ErrTooManyPx }

// decodedSize is the bytes the decoder holds: the pixels in its own format, and the
// coefficients of a progressive JPEG.
func decodedSize(cfg image.Config, data []byte) int64 {
	px := int64(cfg.Width) * int64(cfg.Height)
	bpp := int64(8)
	if _, ok := cfg.ColorModel.(color.Palette); ok {
		bpp = 1
	} else {
		switch cfg.ColorModel {
		case color.GrayModel, color.AlphaModel:
			bpp = 1
		case color.Gray16Model, color.Alpha16Model:
			bpp = 2
		case color.YCbCrModel:
			bpp = 3 // 4:4:4 at most
		case color.NRGBAModel, color.RGBAModel, color.CMYKModel, color.NYCbCrAModel:
			bpp = 4
		}
	}
	return px*bpp + progressiveCoeffs(data, px)
}

// progressiveCoeffs is the memory a progressive JPEG's coefficients take while decoding
// (4 bytes a sample of each component); 0 for any other picture.
func progressiveCoeffs(data []byte, px int64) int64 {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 0
	}
	p := 2
	for p+4 <= len(data) && data[p] == 0xFF {
		marker := data[p+1]
		if marker == 0xDA || marker == 0xD9 {
			return 0
		}
		size := int(binary.BigEndian.Uint16(data[p+2:]))
		if size < 2 || p+2+size > len(data) {
			return 0
		}
		seg := data[p+4 : p+2+size]
		if marker == 0xC0 || marker == 0xC1 {
			return 0
		}
		if marker == 0xC2 {
			if len(seg) < 6 || len(seg) < 6+3*int(seg[5]) {
				return 0
			}
			n := int(seg[5])
			var hmax, vmax, sum int64 = 1, 1, 0
			for i := 0; i < n; i++ {
				hv := seg[6+3*i+1]
				hmax, vmax = max(hmax, int64(hv>>4)), max(vmax, int64(hv&15))
			}
			for i := 0; i < n; i++ {
				hv := seg[6+3*i+1]
				sum += int64(hv>>4) * int64(hv&15)
			}
			return 4 * px * sum / (hmax * vmax)
		}
		p += 2 + size
	}
	return 0
}

func opaque(img image.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok {
		return o.Opaque()
	}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0xffff {
				return false
			}
		}
	}
	return true
}

// orient applies an EXIF orientation (2-8) to the pixels, since the tag itself is not kept.
func orient(img image.Image, o int) image.Image {
	if o < 2 || o > 8 {
		return img
	}
	b := img.Bounds()
	src := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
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
			i, j := src.PixOffset(x, y), dst.PixOffset(dx, dy)
			copy(dst.Pix[j:j+4], src.Pix[i:i+4])
		}
	}
	return dst
}

// exifOrientation reads the orientation tag of a JPEG's EXIF segment; 1 when there is none.
func exifOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	p := 2
	for p+4 <= len(data) && data[p] == 0xFF {
		marker := data[p+1]
		if marker == 0xDA || marker == 0xD9 { // the image data starts
			return 1
		}
		size := int(binary.BigEndian.Uint16(data[p+2:]))
		if size < 2 || p+2+size > len(data) {
			return 1
		}
		seg := data[p+4 : p+2+size]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return tiffOrientation(seg[6:])
		}
		p += 2 + size
	}
	return 1
}

func tiffOrientation(t []byte) int {
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	ifd := int(bo.Uint32(t[4:]))
	if ifd < 8 || ifd+2 > len(t) {
		return 1
	}
	n := int(bo.Uint16(t[ifd:]))
	for i := 0; i < n; i++ {
		e := ifd + 2 + i*12
		if e+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[e:]) == 0x0112 {
			return int(bo.Uint16(t[e+8:]))
		}
	}
	return 1
}
