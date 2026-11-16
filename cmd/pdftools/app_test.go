package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/jinyo/pdftools/internal/pdf"
)

func writeTestPNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 200, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 200; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 37, G: 99, B: 235, A: 255})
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

func TestAppBackendOperations(t *testing.T) {
	app := NewApp()
	tmp := t.TempDir()

	img1 := filepath.Join(tmp, "a.png")
	img2 := filepath.Join(tmp, "b.png")
	writeTestPNG(t, img1)
	writeTestPNG(t, img2)

	items := app.InspectFiles([]string{img1, img2})
	if len(items) != 2 || items[0].Kind != "image" {
		t.Fatalf("unexpected InspectFiles result for images: %+v", items)
	}

	i2pRes, err := app.ImagesToPDF([]string{img1, img2}, "a4")
	if err != nil || i2pRes.PageCount != 2 {
		t.Fatalf("ImagesToPDF failed: %+v, err=%v", i2pRes, err)
	}

	pdfItems := app.InspectFiles([]string{i2pRes.OutputPath})
	if len(pdfItems) != 1 || pdfItems[0].PageCount != 2 {
		t.Fatalf("unexpected InspectFiles result for PDF: %+v", pdfItems)
	}

	mergeRes, err := app.MergePDFs([]string{i2pRes.OutputPath, i2pRes.OutputPath}, "merged_out.pdf", "")
	if err != nil || mergeRes.TotalPages != 4 {
		t.Fatalf("MergePDFs failed: %+v, err=%v", mergeRes, err)
	}

	partialRes, err := app.MergePDFsWithRanges([]pdf.MergeInput{
		{Path: i2pRes.OutputPath, Pages: "1"},
		{Path: i2pRes.OutputPath, Pages: "2"},
	}, "partial_out.pdf", "")
	if err != nil || partialRes.TotalPages != 2 {
		t.Fatalf("MergePDFsWithRanges failed: %+v, err=%v", partialRes, err)
	}

	delRes, err := app.DeletePages(mergeRes.OutputPath, "2, 4", false, "")
	if err != nil || delRes.RemainingPages != 2 {
		t.Fatalf("DeletePages failed: %+v, err=%v", delRes, err)
	}

	extRes, err := app.ExtractPages(mergeRes.OutputPath, "1-2", false, "")
	if err != nil || len(extRes.OutputPaths) != 1 {
		t.Fatalf("ExtractPages failed: %+v, err=%v", extRes, err)
	}

	rotRes, err := app.RotatePages(mergeRes.OutputPath, 90, "all", false, "")
	if err != nil || len(rotRes.RotatedPages) != 4 {
		t.Fatalf("RotatePages failed: %+v, err=%v", rotRes, err)
	}

	reordRes, err := app.ReorderPages(mergeRes.OutputPath, "last-1", false, "")
	if err != nil || reordRes.TotalPages != 4 {
		t.Fatalf("ReorderPages failed: %+v, err=%v", reordRes, err)
	}

	p2iRes, err := app.PDFToImages(i2pRes.OutputPath, "1", "png", 100, "")
	if err != nil || p2iRes.Count != 1 {
		t.Fatalf("PDFToImages failed: %+v, err=%v", p2iRes, err)
	}
}

func TestAppMCPHTTPDefaultsToOffAndToggles(t *testing.T) {
	app := NewApp()
	app.mcpPort = 18765

	st := app.GetMCPStatus()
	if st.Running {
		t.Fatalf("expected MCP HTTP to be OFF by default, got ON (%s)", st.Addr)
	}

	st = app.ToggleMCPHTTP()
	if !st.Running || st.Error != "" {
		t.Fatalf("expected ToggleMCPHTTP to start MCP HTTP, got %+v", st)
	}

	st = app.ToggleMCPHTTP()
	if st.Running {
		t.Fatalf("expected second ToggleMCPHTTP to stop MCP HTTP, got %+v", st)
	}
}

