package app

import (
	"bytes"
	"image/png"
	"testing"
)

func TestBrandAssets(t *testing.T) {
	if logoIcon == nil {
		t.Fatal("logoIcon is nil")
	}
	if unsupported := logoIcon.Unsupported(); len(unsupported) > 0 {
		t.Fatalf("logoIcon contains SVG features unsupported by MyGo: %v", unsupported)
	}
	w, h := logoIcon.Size()
	if w != 256 || h != 256 {
		t.Fatalf("unexpected logoIcon size: %.1fx%.1f, want 256x256", w, h)
	}

	rendered := logoIcon.Image(128, 128, nil)
	if rendered == nil {
		t.Fatal("logoIcon.Image returned nil")
	}
	var nonEmpty int
	for i := 3; i < len(rendered.Pix); i += 4 {
		if rendered.Pix[i] > 0 {
			nonEmpty++
		}
	}
	if nonEmpty == 0 {
		t.Fatal("logoIcon.Image rendered an empty transparent image")
	}

	img, err := png.Decode(bytes.NewReader(AppIconPNG))
	if err != nil {
		t.Fatalf("decode embedded AppIconPNG: %v", err)
	}
	b := img.Bounds()
	if b.Dx() != 512 || b.Dy() != 512 {
		t.Fatalf("unexpected AppIconPNG dimensions: %dx%d, want 512x512", b.Dx(), b.Dy())
	}
}
