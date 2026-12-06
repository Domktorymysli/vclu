package media

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

// peakHeap runs f and gives the most heap in use above the start, sampled every millisecond.
func peakHeap(f func()) uint64 {
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	base := ms.HeapInuse
	var peak atomic.Uint64
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		var m runtime.MemStats
		for {
			runtime.ReadMemStats(&m)
			if m.HeapInuse > base && m.HeapInuse-base > peak.Load() {
				peak.Store(m.HeapInuse - base)
			}
			select {
			case <-done:
				return
			case <-time.After(time.Millisecond):
			}
		}
	}()
	f()
	close(done)
	<-stopped
	return peak.Load()
}

func uniformJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 120
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	// a colour JPEG: encode from RGBA so it carries YCbCr
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(rgba.Pix); i += 4 {
		rgba.Pix[i], rgba.Pix[i+1], rgba.Pix[i+2], rgba.Pix[i+3] = 200, 120, 40, 255
	}
	buf.Reset()
	if err := jpeg.Encode(&buf, rgba, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func uniformPNG16(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA64(image.Rect(0, 0, w, h))
	c := color.NRGBA64{40000, 20000, 10000, 50000}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA64(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// The largest pictures allowed are decoded and scaled within the memory a small board has;
// larger ones are refused by the header.
func TestProcess_PeakHeapWithinBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("encodes pictures of 24 megapixels")
	}
	const limit = 250 << 20
	for _, c := range []struct {
		name    string
		data    []byte
		refused bool
	}{
		{"jpeg 5792x4344", uniformJPEG(t, 5792, 4344), false},
		{"png16 3620x3620", uniformPNG16(t, 3620, 3620), false},
		{"jpeg 8000x6000", uniformJPEG(t, 8000, 6000), true},
		{"png16 4000x4000", uniformPNG16(t, 4000, 4000), true},
	} {
		var err error
		peak := peakHeap(func() { _, err = Process(c.data) })
		t.Logf("%s (%d B): peak %d MB, %v", c.name, len(c.data), peak>>20, err)
		if c.refused != errors.Is(err, ErrTooManyPx) || (!c.refused && err != nil) {
			t.Fatalf("%s: %v", c.name, err)
		}
		if peak > limit {
			t.Fatalf("%s: peak heap %d MB", c.name, peak>>20)
		}
	}
}

func TestProcess_ProgressiveJPEGCountsItsCoefficients(t *testing.T) {
	data := uniformJPEG(t, 64, 48)
	i := bytes.Index(data, []byte{0xFF, 0xC0})
	if i < 0 {
		t.Fatal("no SOF0")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	baseline := decodedSize(cfg, data)
	prog := append([]byte{}, data...)
	prog[i+1] = 0xC2
	// 4:2:0: Y at every pixel, Cb and Cr at a quarter, 4 bytes a sample
	if got, want := decodedSize(cfg, prog)-baseline, int64(64*48*4*6/4); got != want {
		t.Fatalf("coefficients %d B, want %d", got, want)
	}
}
