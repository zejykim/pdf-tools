package pdf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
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

	// Non-destructive output_path collision avoidance when overwrite=false
	resImg2PDFDup, err := ImagesToPDFContext(context.Background(), []string{redPNG}, "a4", pdfA, false)
	if err != nil {
		t.Fatalf("ImagesToPDF non-destructive failed: %v", err)
	}
	if resImg2PDFDup.OutputPath == pdfA {
		t.Fatalf("expected auto-renamed output path when overwrite=false, got %s", resImg2PDFDup.OutputPath)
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
	if err != nil || len(extSplit.OutputPaths) != 2 || extSplit.OutputDir == "" {
		t.Fatalf("ExtractPages split failed: %+v, err=%v", extSplit, err)
	}
	for _, p := range extSplit.OutputPaths {
		if !filepath.IsAbs(p) {
			t.Fatalf("expected absolute extracted path, got %q", p)
		}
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

	// 9. PDF -> Images via embedded WASM PDFium (verifying Korean path + RGB color fidelity)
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

	// Verify context cancellation stops rendering cleanly
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := PDFToImagesContext(canceledCtx, pdfA, "1", "png", 100, filepath.Join(tmp, "canceled"), false, ""); err == nil {
		t.Fatalf("expected error on canceled context")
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

func makeUnembeddedImpactPDF() []byte {
	var b bytes.Buffer
	var offsets []int
	addObj := func(s string) {
		offsets = append(offsets, b.Len())
		b.WriteString(s)
	}
	b.WriteString("%PDF-1.4\n")
	addObj("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	addObj("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
	addObj("3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 120] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>\nendobj\n")
	addObj("4 0 obj\n<< /Type /Font /Subtype /TrueType /BaseFont /Impact /FirstChar 32 /LastChar 122 /Encoding /WinAnsiEncoding /FontDescriptor 6 0 R >>\nendobj\n")
	stream := "BT /F1 48 Tf 20 40 Td (HELLO) Tj ET"
	addObj(fmt.Sprintf("5 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n", len(stream), stream))
	addObj("6 0 obj\n<< /Type /FontDescriptor /FontName /Impact /Flags 32 /FontBBox [0 0 1000 1000] /ItalicAngle 0 /Ascent 800 /Descent -200 /CapHeight 700 /StemV 80 >>\nendobj\n")
	xrefPos := b.Len()
	b.WriteString(fmt.Sprintf("xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1))
	for _, off := range offsets {
		b.WriteString(fmt.Sprintf("%010d 00000 n \n", off))
	}
	b.WriteString(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xrefPos))
	return b.Bytes()
}

func countDarkPixelsPNG(t *testing.T, path string) int {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open png: %v", err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}
	b := img.Bounds()
	dark := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			if r < 0xe000 || g < 0xe000 || bl < 0xe000 {
				dark++
			}
		}
	}
	return dark
}

func TestWindowsSystemFontsMount(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows-specific system font mount test")
	}
	fontsDir := resolveWindowsFontsDir()
	if fontsDir == "" {
		t.Skip("Windows Fonts directory not available")
	}
	if _, err := os.Stat(filepath.Join(fontsDir, "impact.ttf")); err != nil {
		t.Skip("impact.ttf not present in Windows Fonts")
	}

	tmp := t.TempDir()
	pdfPath := filepath.Join(tmp, "unembedded_impact.pdf")
	if err := os.WriteFile(pdfPath, makeUnembeddedImpactPDF(), 0o644); err != nil {
		t.Fatalf("write pdf: %v", err)
	}

	noFonts := NewRenderer(RendererConfig{DisableSystemFonts: true})
	defer noFonts.Close()
	resNoFont, err := noFonts.PDFToImages(context.Background(), pdfPath, "1", "png", 150, filepath.Join(tmp, "nofont"), false, "")
	if err != nil {
		t.Fatalf("render without fonts failed: %v", err)
	}

	withFonts := NewRenderer(RendererConfig{})
	defer withFonts.Close()
	resWithFont, err := withFonts.PDFToImages(context.Background(), pdfPath, "1", "png", 150, filepath.Join(tmp, "withfont"), false, "")
	if err != nil {
		t.Fatalf("render with system fonts failed: %v", err)
	}

	pxNoFont := countDarkPixelsPNG(t, resNoFont.ImagePaths[0])
	pxWithFont := countDarkPixelsPNG(t, resWithFont.ImagePaths[0])
	if pxWithFont <= pxNoFont {
		t.Fatalf("expected Impact system font mount to render thicker glyphs than fallback (%d <= %d)", pxWithFont, pxNoFont)
	}
}

func TestExtractPagesSplitNumericOrder(t *testing.T) {
	tmp := t.TempDir()
	imgs := make([]string, 12)
	for i := 0; i < 12; i++ {
		w, h := 160, 200
		switch i + 1 {
		case 2:
			w, h = 200, 300
		case 10:
			w, h = 320, 440
		case 12:
			w, h = 480, 240
		}
		p := filepath.Join(tmp, fmt.Sprintf("img_%02d.png", i+1))
		createSolidPNG(t, p, w, h, color.RGBA{R: 50, G: 100, B: 200, A: 255})
		imgs[i] = p
	}

	pdfPath := filepath.Join(tmp, "multi12.pdf")
	if _, err := ImagesToPDF(imgs, "original", pdfPath); err != nil {
		t.Fatalf("ImagesToPDF failed: %v", err)
	}

	selRes, err := ExtractPages(pdfPath, "2, 10, 12", true, filepath.Join(tmp, "sel_out"), "")
	if err != nil {
		t.Fatalf("ExtractPages split(2,10,12) failed: %v", err)
	}
	wantSuffixes := []string{"_p002.pdf", "_p010.pdf", "_p012.pdf"}
	wantDims := [][2]float64{{200, 300}, {320, 440}, {480, 240}}
	if len(selRes.OutputPaths) != len(wantSuffixes) {
		t.Fatalf("expected %d files, got %d (%v)", len(wantSuffixes), len(selRes.OutputPaths), selRes.OutputPaths)
	}
	for i, outPath := range selRes.OutputPaths {
		if !strings.HasSuffix(outPath, wantSuffixes[i]) {
			t.Fatalf("output[%d] = %q, want suffix %q", i, outPath, wantSuffixes[i])
		}
		info, err := GetPDFInfo(outPath, "")
		if err != nil || info.PageCount != 1 || len(info.PageSizes) != 1 {
			t.Fatalf("GetPDFInfo(%s) failed: %+v, err=%v", outPath, info, err)
		}
		ps := info.PageSizes[0]
		if math.Abs(ps.WidthPt-wantDims[i][0]) > 2 || math.Abs(ps.HeightPt-wantDims[i][1]) > 2 {
			t.Fatalf("output[%d] (%s) dimensions = %.1fx%.1f, want %.1fx%.1f",
				i, filepath.Base(outPath), ps.WidthPt, ps.HeightPt, wantDims[i][0], wantDims[i][1])
		}
	}

	allRes, err := ExtractPages(pdfPath, "all", true, filepath.Join(tmp, "all_out"), "")
	if err != nil {
		t.Fatalf("ExtractPages split(all) failed: %v", err)
	}
	if len(allRes.OutputPaths) != 12 {
		t.Fatalf("expected 12 files, got %d", len(allRes.OutputPaths))
	}
	for i, outPath := range allRes.OutputPaths {
		want := fmt.Sprintf("_p%03d.pdf", i+1)
		if !strings.HasSuffix(outPath, want) {
			t.Fatalf("all output[%d] = %q, want suffix %q", i, outPath, want)
		}
	}
}

func TestWithSafeOutputPreservesExistingOnRenameError(t *testing.T) {
	tmp := t.TempDir()
	targetDir := filepath.Join(tmp, "existing_dir.pdf")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	marker := filepath.Join(targetDir, "keep.txt")
	if err := os.WriteFile(marker, []byte("keep-me"), 0o644); err != nil {
		t.Fatalf("write marker: %v", err)
	}

	err := WithSafeOutput(targetDir, func(tmpOut string) error {
		return os.WriteFile(tmpOut, []byte("new-pdf"), 0o644)
	})
	if err == nil {
		t.Fatalf("expected WithSafeOutput to fail when destination is a directory")
	}
	if raw, readErr := os.ReadFile(marker); readErr != nil || string(raw) != "keep-me" {
		t.Fatalf("existing destination directory/marker was damaged: raw=%q, err=%v", string(raw), readErr)
	}
	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".pdftools_tmp_") {
			t.Fatalf("temporary file leaked: %s", e.Name())
		}
	}
}

func makeLargeMediaBoxPDF(sizePt int) []byte {
	var b bytes.Buffer
	var offsets []int
	addObj := func(s string) {
		offsets = append(offsets, b.Len())
		b.WriteString(s)
	}
	b.WriteString("%PDF-1.4\n")
	addObj("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	addObj("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
	addObj(fmt.Sprintf("3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] >>\nendobj\n", sizePt, sizePt))
	xrefPos := b.Len()
	b.WriteString(fmt.Sprintf("xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1))
	for _, off := range offsets {
		b.WriteString(fmt.Sprintf("%010d 00000 n \n", off))
	}
	b.WriteString(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xrefPos))
	return b.Bytes()
}

func TestPDFToImagesPixelLimit(t *testing.T) {
	tmp := t.TempDir()

	// 2400x2400pt at 600 DPI -> 20000x20000 px (400M > 100M), recommended max DPI: 300
	largePDF := filepath.Join(tmp, "large.pdf")
	if err := os.WriteFile(largePDF, makeLargeMediaBoxPDF(2400), 0o644); err != nil {
		t.Fatalf("write large pdf: %v", err)
	}
	outDir := filepath.Join(tmp, "out")
	_, err := PDFToImagesContext(context.Background(), largePDF, "1", "png", 600, outDir, false, "")
	if err == nil {
		t.Fatalf("expected pixel limit error for 2400x2400pt at 600 DPI")
	}
	if !strings.Contains(err.Error(), "렌더링 크기가 너무 큽니다") || !strings.Contains(err.Error(), "권장 최대 DPI: 300") {
		t.Fatalf("unexpected error message: %v", err)
	}
	if _, statErr := os.Stat(outDir); !os.IsNotExist(statErr) {
		t.Fatalf("expected output dir not to be created on pixel-limit rejection")
	}

	// 14400x14400pt exceeds limit even at MinDPI (72)
	hugePDF := filepath.Join(tmp, "huge.pdf")
	if err := os.WriteFile(hugePDF, makeLargeMediaBoxPDF(14400), 0o644); err != nil {
		t.Fatalf("write huge pdf: %v", err)
	}
	_, hugeErr := PDFToImagesContext(context.Background(), hugePDF, "1", "png", 600, filepath.Join(tmp, "out_huge"), false, "")
	if hugeErr == nil || !strings.Contains(hugeErr.Error(), "최소 DPI") {
		t.Fatalf("expected min-DPI limit error for 14400x14400pt, got %v", hugeErr)
	}
}

func TestGetPDFInfoSentinelPasswordErrors(t *testing.T) {
	tmp := t.TempDir()
	img := filepath.Join(tmp, "p.png")
	createSolidPNG(t, img, 200, 300, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	plainPDF := filepath.Join(tmp, "plain.pdf")
	if _, err := ImagesToPDF([]string{img}, "a4", plainPDF); err != nil {
		t.Fatalf("ImagesToPDF failed: %v", err)
	}

	encPDF := filepath.Join(tmp, "encrypted.pdf")
	conf := model.NewAESConfiguration("secret123", "owner123", 256)
	if err := api.EncryptFile(context.Background(), plainPDF, encPDF, conf); err != nil {
		t.Fatalf("EncryptFile failed: %v", err)
	}

	if _, err := GetPDFInfo(encPDF, ""); !errors.Is(err, ErrPasswordRequired) || errors.Is(err, ErrWrongPassword) {
		t.Fatalf("expected ErrPasswordRequired for empty password, got %v", err)
	}
	if _, err := GetPDFInfo(encPDF, "wrong"); !errors.Is(err, ErrWrongPassword) || errors.Is(err, ErrPasswordRequired) {
		t.Fatalf("expected ErrWrongPassword for wrong password, got %v", err)
	}
	info, err := GetPDFInfo(encPDF, "secret123")
	if err != nil || !info.Encrypted || info.PageCount != 1 {
		t.Fatalf("expected encrypted PDF unlock to succeed, got info=%+v, err=%v", info, err)
	}

	corruptPDF := filepath.Join(tmp, "corrupt.pdf")
	if err := os.WriteFile(corruptPDF, []byte("not a valid pdf encrypt password"), 0o644); err != nil {
		t.Fatalf("write corrupt: %v", err)
	}
	_, corruptErr := GetPDFInfo(corruptPDF, "")
	if corruptErr == nil {
		t.Fatalf("expected error on corrupt file")
	}
	if errors.Is(corruptErr, ErrPasswordRequired) || errors.Is(corruptErr, ErrWrongPassword) {
		t.Fatalf("corrupt non-PDF should not trigger password sentinel errors: %v", corruptErr)
	}
}
