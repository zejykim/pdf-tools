package pdf

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func createSolidPNG(t *testing.T, path string, w, h int, c color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create png: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
}

func TestParsePageExpressions(t *testing.T) {
	p, _, err := ParsePageSelection("1-3, 5, last", 6)
	if err != nil {
		t.Fatalf("ParsePageSelection error: %v", err)
	}
	want := []int{1, 2, 3, 5, 6}
	if len(p) != len(want) {
		t.Fatalf("got %v, want %v", p, want)
	}
	for i := range want {
		if p[i] != want[i] {
			t.Fatalf("got %v, want %v", p, want)
		}
	}

	odd, _, err := ParsePageSelection("odd", 5)
	if err != nil || len(odd) != 3 || odd[0] != 1 || odd[1] != 3 || odd[2] != 5 {
		t.Fatalf("odd failed: %v, %v", odd, err)
	}

	rev, _, err := ParsePageOrder("last-1", 4)
	if err != nil {
		t.Fatalf("ParsePageOrder reverse failed: %v", err)
	}
	wantRev := []int{4, 3, 2, 1}
	for i := range wantRev {
		if rev[i] != wantRev[i] {
			t.Fatalf("got %v, want %v", rev, wantRev)
		}
	}

	if _, _, err := ParsePageSelection("10", 5); err == nil {
		t.Fatalf("expected out-of-range error")
	}
}

func TestFullPDFWorkflow(t *testing.T) {
	tmp := t.TempDir()

	// 1. Create sample colored PNG images (Red, Green, Blue)
	redPNG := filepath.Join(tmp, "p1_red.png")
	greenPNG := filepath.Join(tmp, "p2_green.png")
	bluePNG := filepath.Join(tmp, "p3_blue.png")
	createSolidPNG(t, redPNG, 400, 600, color.RGBA{R: 230, G: 20, B: 20, A: 255})
	createSolidPNG(t, greenPNG, 400, 600, color.RGBA{R: 20, G: 220, B: 20, A: 255})
	createSolidPNG(t, bluePNG, 400, 600, color.RGBA{R: 20, G: 30, B: 235, A: 255})

	imgInfo, err := GetImageInfo(redPNG)
	if err != nil || imgInfo.Width != 400 || imgInfo.Height != 600 || imgInfo.Format != "PNG" {
		t.Fatalf("GetImageInfo unexpected: %+v, err=%v", imgInfo, err)
	}

	// 2. Images -> PDF (A4)
	pdfA := filepath.Join(tmp, "한글_테스트문서.pdf")
	resImg2PDF, err := ImagesToPDF([]string{redPNG, greenPNG, bluePNG}, "a4", pdfA)
	if err != nil {
		t.Fatalf("ImagesToPDF failed: %v", err)
	}
	if resImg2PDF.PageCount != 3 {
		t.Fatalf("expected 3 pages, got %d", resImg2PDF.PageCount)
	}

	// 3. GetPDFInfo
	info, err := GetPDFInfo(pdfA, "")
	if err != nil {
		t.Fatalf("GetPDFInfo failed: %v", err)
	}
	if info.PageCount != 3 || len(info.PageSizes) != 3 {
		t.Fatalf("unexpected info: %+v", info)
	}
	if info.PageSizes[0].Label != "A4 세로" {
		t.Fatalf("expected A4 세로, got %q", info.PageSizes[0].Label)
	}

	// 4. MergePDFs
	pdfB := filepath.Join(tmp, "second.pdf")
	if _, err := ImagesToPDF([]string{redPNG}, "original", pdfB); err != nil {
		t.Fatalf("ImagesToPDF original failed: %v", err)
	}
	mergedRes, err := MergePDFs([]string{pdfA, pdfB}, "", "")
	if err != nil {
		t.Fatalf("MergePDFs failed: %v", err)
	}
	if mergedRes.TotalPages != 4 {
		t.Fatalf("expected 4 merged pages, got %d", mergedRes.TotalPages)
	}

	// 4b. MergePDFsWithPages (select specific pages per file)
	partialMergeRes, err := MergePDFsWithPages([]MergeInput{
		{Path: pdfA, Pages: "1, 3"},
		{Path: pdfB, Pages: "all"},
	}, filepath.Join(tmp, "partial_merged.pdf"), "")
	if err != nil {
		t.Fatalf("MergePDFsWithPages failed: %v", err)
	}
	if partialMergeRes.TotalPages != 3 {
		t.Fatalf("expected 3 partially merged pages, got %d", partialMergeRes.TotalPages)
	}

	// 5. DeletePages (delete page 2 and last)
	delRes, err := DeletePages(mergedRes.OutputPath, "2, last", "", false, "")
	if err != nil {
		t.Fatalf("DeletePages failed: %v", err)
	}
	if delRes.RemainingPages != 2 {
		t.Fatalf("expected 2 remaining pages, got %d", delRes.RemainingPages)
	}

	// 6. ExtractPages (combined & split)
	extSingle, err := ExtractPages(pdfA, "1, 3", false, "", "")
	if err != nil || len(extSingle.OutputPaths) != 1 {
		t.Fatalf("ExtractPages combined failed: %+v, err=%v", extSingle, err)
	}
	extSplit, err := ExtractPages(pdfA, "1-2", true, "", "")
	if err != nil || len(extSplit.OutputPaths) != 2 {
		t.Fatalf("ExtractPages split failed: %+v, err=%v", extSplit, err)
	}

	// 7. RotatePages (90 deg on page 1)
	rotRes, err := RotatePages(pdfA, 90, "1", "", false, "")
	if err != nil {
		t.Fatalf("RotatePages failed: %v", err)
	}
	rotInfo, err := GetPDFInfo(rotRes.OutputPath, "")
	if err != nil {
		t.Fatalf("GetPDFInfo rotated failed: %v", err)
	}
	if rotInfo.PageSizes[0].Label != "A4 가로" {
		t.Fatalf("expected rotated page 1 to be A4 가로, got %q", rotInfo.PageSizes[0].Label)
	}

	// 8. ReorderPages (reverse: 3, 2, 1)
	reordRes, err := ReorderPages(pdfA, "last-1", "", false, "")
	if err != nil {
		t.Fatalf("ReorderPages failed: %v", err)
	}
	if reordRes.TotalPages != 3 {
		t.Fatalf("expected 3 reordered pages, got %d", reordRes.TotalPages)
	}

	// 9. PDF -> Images via dist/lib/pdfium.dll (also verifying Korean path + RGB color fidelity)
	imgOutDir := filepath.Join(tmp, "rendered_png")
	pdf2ImgRes, err := PDFToImages(pdfA, "1, 3", "png", 100, imgOutDir, "")
	if err != nil {
		t.Fatalf("PDFToImages png failed: %v", err)
	}
	if pdf2ImgRes.Count != 2 {
		t.Fatalf("expected 2 rendered images, got %d", pdf2ImgRes.Count)
	}

	// Verify page 1 is still predominantly Red (no BGRA/RGBA channel swap bug)
	f, err := os.Open(pdf2ImgRes.ImagePaths[0])
	if err != nil {
		t.Fatalf("open rendered png: %v", err)
	}
	defer f.Close()
	decoded, err := png.Decode(f)
	if err != nil {
		t.Fatalf("decode rendered png: %v", err)
	}
	b := decoded.Bounds()
	c := color.RGBAModel.Convert(decoded.At(b.Dx()/2, b.Dy()/2)).(color.RGBA)
	if c.R < 180 || c.B > 60 {
		t.Fatalf("color channel mismatch on page 1 center pixel: got RGBA(%d,%d,%d,%d), expected Red", c.R, c.G, c.B, c.A)
	}

	// Verify JPG output at 200 DPI too
	jpgOutDir := filepath.Join(tmp, "rendered_jpg")
	jpgRes, err := PDFToImages(pdfA, "2", "jpg", 200, jpgOutDir, "")
	if err != nil || jpgRes.Count != 1 {
		t.Fatalf("PDFToImages jpg failed: %+v, err=%v", jpgRes, err)
	}

	// Verify A3 page size for ImagesToPDF
	pdfA3 := filepath.Join(tmp, "a3_output.pdf")
	a3Res, err := ImagesToPDF([]string{redPNG}, "a3", pdfA3)
	if err != nil || a3Res.PageCount != 1 {
		t.Fatalf("ImagesToPDF a3 failed: %+v, err=%v", a3Res, err)
	}
	a3Info, err := GetPDFInfo(pdfA3, "")
	if err != nil || len(a3Info.PageSizes) != 1 || a3Info.PageSizes[0].Label != "A3 세로" {
		t.Fatalf("expected A3 세로, got %+v (err=%v)", a3Info, err)
	}
}

