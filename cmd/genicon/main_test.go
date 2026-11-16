package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestGenerateIconAndSyso(t *testing.T) {
	tmp := t.TempDir()
	pngPath := filepath.Join(tmp, "icon.png")
	icoPath := filepath.Join(tmp, "appicon.ico")
	sysoPath := filepath.Join(tmp, "res.syso")

	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 37, G: 99, B: 235, A: 255})
		}
	}
	f, err := os.Create(pngPath)
	if err != nil {
		t.Fatalf("create png: %v", err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatalf("encode png: %v", err)
	}
	_ = f.Close()

	if err := generateIconAndSyso(pngPath, icoPath, sysoPath); err != nil {
		t.Fatalf("generateIconAndSyso failed: %v", err)
	}

	icoStat, err := os.Stat(icoPath)
	if err != nil || icoStat.Size() == 0 {
		t.Fatalf("expected non-empty ico file, err=%v", err)
	}
	sysoStat, err := os.Stat(sysoPath)
	if err != nil || sysoStat.Size() == 0 {
		t.Fatalf("expected non-empty syso file, err=%v", err)
	}
}
