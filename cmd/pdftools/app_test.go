package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	mcpserver "github.com/zejykim/pdf-tools/internal/mcp"
	"github.com/zejykim/pdf-tools/internal/pdf"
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
	app := NewApp(Version)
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
	app := NewApp(Version)
	app.mcpPort = 18765
	_, _ = app.ConfigureMCPHTTP(false, 18765)

	st := app.GetMCPStatus()
	if st.Running || st.Port != 18765 {
		t.Fatalf("expected MCP HTTP to be OFF at port 18765, got %+v", st)
	}

	st = app.ToggleMCPHTTP()
	if !st.Running || st.Error != "" || st.Endpoint != "http://127.0.0.1:18765/mcp" {
		t.Fatalf("expected ToggleMCPHTTP to start MCP HTTP, got %+v", st)
	}

	st = app.ToggleMCPHTTP()
	if st.Running {
		t.Fatalf("expected second ToggleMCPHTTP to stop MCP HTTP, got %+v", st)
	}
}

func TestAppAPIHandlerEndpoints(t *testing.T) {
	settingsFile := filepath.Join(t.TempDir(), "mcp_settings.json")
	app := &App{
		version: Version,
		mcpHTTP: mcpserver.NewHTTPManagerWithSettings(Version, settingsFile),
		mcpPort: mcpserver.DefaultHTTPPort,
	}
	handler := app.APIHandler()
	tmp := t.TempDir()

	// GET /api/about
	wAbout := httptest.NewRecorder()
	handler.ServeHTTP(wAbout, httptest.NewRequest(http.MethodGet, "/api/about", nil))
	if wAbout.Code != http.StatusOK || !strings.Contains(wAbout.Body.String(), `"PDF Tools"`) || !strings.Contains(wAbout.Body.String(), "Kim Jinyoung") {
		t.Fatalf("GET /api/about unexpected (%d): %s", wAbout.Code, wAbout.Body.String())
	}

	// GET /api/appicon.png
	wIcon := httptest.NewRecorder()
	handler.ServeHTTP(wIcon, httptest.NewRequest(http.MethodGet, "/api/appicon.png", nil))
	if wIcon.Code != http.StatusOK || wIcon.Header().Get("Content-Type") != "image/png" || wIcon.Body.Len() == 0 {
		t.Fatalf("GET /api/appicon.png failed (%d): ct=%s len=%d", wIcon.Code, wIcon.Header().Get("Content-Type"), wIcon.Body.Len())
	}

	// GET /api/licenses
	wLic := httptest.NewRecorder()
	handler.ServeHTTP(wLic, httptest.NewRequest(http.MethodGet, "/api/licenses", nil))
	if wLic.Code != http.StatusOK || !strings.Contains(wLic.Body.String(), "pdfcpu") || !strings.Contains(wLic.Body.String(), "PDFium") {
		t.Fatalf("GET /api/licenses unexpected (%d): len=%d", wLic.Code, wLic.Body.Len())
	}

	img := filepath.Join(tmp, "sample.png")
	writeTestPNG(t, img)

	// POST /api/images-to-pdf
	body, _ := json.Marshal(map[string]any{
		"input_paths": []string{img},
		"page_size":   "a4",
	})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/images-to-pdf", bytes.NewReader(body)))
	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/images-to-pdf failed (%d): %s", w.Code, w.Body.String())
	}
	var i2p pdf.ImagesToPDFResult
	if err := json.Unmarshal(w.Body.Bytes(), &i2p); err != nil || i2p.PageCount != 1 {
		t.Fatalf("unexpected images-to-pdf payload: %s, err=%v", w.Body.String(), err)
	}

	// POST /api/pdf-to-images
	p2iBody, _ := json.Marshal(map[string]any{
		"input_path": i2p.OutputPath,
		"pages":      "1",
		"format":     "png",
		"dpi":        100,
	})
	w2 := httptest.NewRecorder()
	handler.ServeHTTP(w2, httptest.NewRequest(http.MethodPost, "/api/pdf-to-images", bytes.NewReader(p2iBody)))
	if w2.Code != http.StatusOK {
		t.Fatalf("POST /api/pdf-to-images failed (%d): %s", w2.Code, w2.Body.String())
	}

	// GET /api/mcp/status + POST /api/mcp/config (custom port + persistence)
	w3 := httptest.NewRecorder()
	handler.ServeHTTP(w3, httptest.NewRequest(http.MethodGet, "/api/mcp/status", nil))
	if w3.Code != http.StatusOK {
		t.Fatalf("GET /api/mcp/status failed: %d", w3.Code)
	}

	cfgBody, _ := json.Marshal(map[string]any{"enabled": true, "port": 18766})
	w4 := httptest.NewRecorder()
	handler.ServeHTTP(w4, httptest.NewRequest(http.MethodPost, "/api/mcp/config", bytes.NewReader(cfgBody)))
	if w4.Code != http.StatusOK {
		t.Fatalf("POST /api/mcp/config failed: %d", w4.Code)
	}
	var st mcpserver.HTTPStatus
	_ = json.Unmarshal(w4.Body.Bytes(), &st)
	if !st.Running || !st.Enabled || st.Port != 18766 || st.Endpoint != "http://127.0.0.1:18766/mcp" {
		t.Fatalf("expected MCP HTTP running on 18766, got %+v", st)
	}

	// Invalid port error check
	badBody, _ := json.Marshal(map[string]any{"enabled": true, "port": 70000})
	wBad := httptest.NewRecorder()
	handler.ServeHTTP(wBad, httptest.NewRequest(http.MethodPost, "/api/mcp/config", bytes.NewReader(badBody)))
	var badSt mcpserver.HTTPStatus
	_ = json.Unmarshal(wBad.Body.Bytes(), &badSt)
	if badSt.Error == "" {
		t.Fatalf("expected port validation error, got %+v", badSt)
	}

	// Stop server & verify persisted reload
	_, _ = app.ConfigureMCPHTTP(false, 18766)
	app2 := &App{
		version: Version,
		mcpHTTP: mcpserver.NewHTTPManagerWithSettings(Version, settingsFile),
		mcpPort: mcpserver.DefaultHTTPPort,
	}
	reloaded := app2.InitMCPFromDisk()
	if reloaded.Port != 18766 || reloaded.Running {
		t.Fatalf("expected persisted port 18766 (stopped), got %+v", reloaded)
	}
}

func TestRevealInExplorerPathValidation(t *testing.T) {
	app := NewApp(Version)
	if err := app.RevealInExplorer(""); err != nil {
		t.Fatalf("expected nil for empty path, got %v", err)
	}
	if err := app.RevealInExplorer(filepath.Join(t.TempDir(), "does_not_exist.pdf")); err == nil {
		t.Fatalf("expected error for non-existent path")
	}
}

func TestInspectPDFPasswordClassification(t *testing.T) {
	app := NewApp(Version)
	handler := app.APIHandler()
	tmp := t.TempDir()

	img := filepath.Join(tmp, "a.png")
	writeTestPNG(t, img)
	plainRes, err := pdf.ImagesToPDF([]string{img}, "a4", filepath.Join(tmp, "plain.pdf"))
	if err != nil {
		t.Fatalf("ImagesToPDF failed: %v", err)
	}
	encPath := filepath.Join(tmp, "enc.pdf")
	conf := model.NewAESConfiguration("secret123", "owner123", 256)
	if err := api.EncryptFile(t.Context(), plainRes.OutputPath, encPath, conf); err != nil {
		t.Fatalf("EncryptFile failed: %v", err)
	}

	inspectReq := func(path, pw string) FileItem {
		t.Helper()
		payload, _ := json.Marshal(map[string]string{"path": path, "password": pw})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/inspect-pdf", bytes.NewReader(payload)))
		if w.Code != http.StatusOK {
			t.Fatalf("inspect-pdf failed (%d): %s", w.Code, w.Body.String())
		}
		var item FileItem
		if err := json.Unmarshal(w.Body.Bytes(), &item); err != nil {
			t.Fatalf("unmarshal FileItem: %v", err)
		}
		return item
	}

	itemEmpty := inspectReq(encPath, "")
	if !itemEmpty.NeedsPassword || itemEmpty.WrongPassword || itemEmpty.SizeLabel != "암호 확인 필요" {
		t.Fatalf("unexpected empty-password FileItem: %+v", itemEmpty)
	}

	itemWrong := inspectReq(encPath, "wrong")
	if !itemWrong.NeedsPassword || !itemWrong.WrongPassword || itemWrong.SizeLabel != "암호가 올바르지 않습니다" {
		t.Fatalf("unexpected wrong-password FileItem: %+v", itemWrong)
	}

	itemOK := inspectReq(encPath, "secret123")
	if itemOK.NeedsPassword || itemOK.WrongPassword || !itemOK.Encrypted || itemOK.PageCount != 1 {
		t.Fatalf("unexpected unlocked FileItem: %+v", itemOK)
	}

	corruptPath := filepath.Join(tmp, "corrupt.pdf")
	if err := os.WriteFile(corruptPath, []byte("broken pdf encrypt password"), 0o644); err != nil {
		t.Fatalf("write corrupt: %v", err)
	}
	itemCorrupt := inspectReq(corruptPath, "")
	if itemCorrupt.NeedsPassword || itemCorrupt.WrongPassword || itemCorrupt.Error == "" {
		t.Fatalf("unexpected corrupt FileItem: %+v", itemCorrupt)
	}
}
