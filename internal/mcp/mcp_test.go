package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type handlerRoundTripper struct {
	handler http.Handler
}

func (rt handlerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	rt.handler.ServeHTTP(rec, req)
	resp := rec.Result()
	if resp.Body == nil {
		resp.Body = io.NopCloser(bytes.NewReader(nil))
	}
	return resp, nil
}

func createMCPTestPNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 120, 160))
	for y := 0; y < 160; y++ {
		for x := 0; x < 120; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 30, G: 110, B: 220, A: 255})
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

func TestHTTPHandlerEndpointsAndLegacySSEDisabled(t *testing.T) {
	handler := NewHTTPHandler("2.0.1", "127.0.0.1:8765")

	// 1. Test /health
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"ok"`) {
		t.Fatalf("unexpected /health response (%d): %s", w.Code, w.Body.String())
	}

	// 2. Verify legacy /sse and /message endpoints are removed (404)
	for _, legacyPath := range []string{"/sse", "/message"} {
		wLeg := httptest.NewRecorder()
		reqLeg := httptest.NewRequest(http.MethodGet, legacyPath, nil)
		handler.ServeHTTP(wLeg, reqLeg)
		if wLeg.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for legacy %s, got %d", legacyPath, wLeg.Code)
		}
	}

	// 3. Test Streamable HTTP /mcp via go-sdk client using in-memory RoundTripper
	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             "http://localhost/mcp",
		HTTPClient:           &http.Client{Transport: handlerRoundTripper{handler: handler}},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("StreamableClientTransport Connect failed: %v", err)
	}
	defer session.Close()

	toolsRes, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	if len(toolsRes.Tools) != 8 {
		t.Fatalf("expected 8 tools, got %d", len(toolsRes.Tools))
	}

	expectedNames := map[string]bool{
		"pdf_get_info":      false,
		"pdf_merge":         false,
		"pdf_delete_pages":  false,
		"pdf_extract_pages": false,
		"pdf_rotate_pages":  false,
		"pdf_reorder_pages": false,
		"pdf_to_images":     false,
		"images_to_pdf":     false,
	}
	for _, tool := range toolsRes.Tools {
		if _, ok := expectedNames[tool.Name]; !ok {
			t.Fatalf("unexpected tool name: %s", tool.Name)
		}
		expectedNames[tool.Name] = true
		if tool.Annotations == nil {
			t.Fatalf("expected ToolAnnotations on %s", tool.Name)
		}
		if tool.Name == "pdf_get_info" {
			if !tool.Annotations.ReadOnlyHint {
				t.Fatalf("expected ReadOnlyHint=true on pdf_get_info")
			}
			if tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint {
				t.Fatalf("expected DestructiveHint=false on pdf_get_info")
			}
		} else {
			if tool.Annotations.ReadOnlyHint {
				t.Fatalf("expected ReadOnlyHint=false on %s", tool.Name)
			}
			if tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint {
				t.Fatalf("expected DestructiveHint=true on %s", tool.Name)
			}
		}
	}
	for name, seen := range expectedNames {
		if !seen {
			t.Fatalf("missing tool %s", name)
		}
	}

	// 4. Verify CrossOriginProtection rejects cross-origin browser requests to /mcp
	reqCross := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{}`))
	reqCross.Header.Set("Origin", "https://evil.example")
	reqCross.Header.Set("Sec-Fetch-Site", "cross-site")
	wCross := httptest.NewRecorder()
	handler.ServeHTTP(wCross, reqCross)
	if wCross.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for cross-origin POST /mcp, got %d", wCross.Code)
	}
}

func TestRunHTTPRemoteHostGuard(t *testing.T) {
	err := Run("2.0.1", []string{"--http", "--host", "0.0.0.0"})
	if err == nil || !strings.Contains(err.Error(), "--allow-remote") {
		t.Fatalf("expected --allow-remote error for 0.0.0.0, got %v", err)
	}

	loopbackCases := map[string]bool{
		"127.0.0.1":   true,
		"localhost":   true,
		"LOCALHOST":   true,
		"::1":         true,
		"[::1]":       true,
		"":            true,
		"0.0.0.0":     false,
		"192.168.1.2": false,
		"example.com": false,
	}
	for host, want := range loopbackCases {
		if got := isLoopbackHost(host); got != want {
			t.Fatalf("isLoopbackHost(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestMCPToolRoundTripAndErrors(t *testing.T) {
	ctx := context.Background()
	srv := NewServer("2.0.1")
	t1, t2 := mcp.NewInMemoryTransports()

	serverSess, err := srv.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("server Connect failed: %v", err)
	}
	defer serverSess.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	clientSess, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client Connect failed: %v", err)
	}
	defer clientSess.Close()

	tmp := t.TempDir()
	img1 := filepath.Join(tmp, "a.png")
	img2 := filepath.Join(tmp, "b.png")
	createMCPTestPNG(t, img1)
	createMCPTestPNG(t, img2)

	pdfOut := filepath.Join(tmp, "out.pdf")
	resI2P, err := clientSess.CallTool(ctx, &mcp.CallToolParams{
		Name: "images_to_pdf",
		Arguments: map[string]any{
			"input_paths": []string{img1, img2},
			"page_size":   "a4",
			"output_path": pdfOut,
		},
	})
	if err != nil || resI2P.IsError {
		t.Fatalf("images_to_pdf failed: res=%+v, err=%v", resI2P, err)
	}

	var i2pOut ImagesToPDFOutput
	if err := json.Unmarshal([]byte(resI2P.Content[0].(*mcp.TextContent).Text), &i2pOut); err != nil {
		t.Fatalf("unmarshal images_to_pdf output: %v", err)
	}
	if i2pOut.Status != "success" || i2pOut.PageCount != 2 || !filepath.IsAbs(i2pOut.OutputPath) {
		t.Fatalf("unexpected images_to_pdf output: %+v", i2pOut)
	}

	resInfo, err := clientSess.CallTool(ctx, &mcp.CallToolParams{
		Name: "pdf_get_info",
		Arguments: map[string]any{
			"path": pdfOut,
		},
	})
	if err != nil || resInfo.IsError {
		t.Fatalf("pdf_get_info failed: res=%+v, err=%v", resInfo, err)
	}
	var infoOut PDFGetInfoOutput
	if err := json.Unmarshal([]byte(resInfo.Content[0].(*mcp.TextContent).Text), &infoOut); err != nil {
		t.Fatalf("unmarshal pdf_get_info output: %v", err)
	}
	if infoOut.Status != "success" || infoOut.PageCount != 2 {
		t.Fatalf("unexpected pdf_get_info output: %+v", infoOut)
	}

	imgDir := filepath.Join(tmp, "imgs")
	resP2I, err := clientSess.CallTool(ctx, &mcp.CallToolParams{
		Name: "pdf_to_images",
		Arguments: map[string]any{
			"input_path": pdfOut,
			"pages":      "1-2",
			"format":     "png",
			"dpi":        100,
			"output_dir": imgDir,
		},
	})
	if err != nil || resP2I.IsError {
		t.Fatalf("pdf_to_images failed: res=%+v, err=%v", resP2I, err)
	}
	var p2iOut PDFToImagesOutput
	if err := json.Unmarshal([]byte(resP2I.Content[0].(*mcp.TextContent).Text), &p2iOut); err != nil {
		t.Fatalf("unmarshal pdf_to_images output: %v", err)
	}
	if p2iOut.Status != "success" || p2iOut.Count != 2 || len(p2iOut.OutputFiles) != 2 || p2iOut.OutputDir != imgDir {
		t.Fatalf("unexpected pdf_to_images output: %+v", p2iOut)
	}

	// Verify actionable error sets IsError=true
	errRes, err := clientSess.CallTool(ctx, &mcp.CallToolParams{
		Name: "pdf_delete_pages",
		Arguments: map[string]any{
			"input_path": pdfOut,
			"pages":      "99",
		},
	})
	if err != nil {
		t.Fatalf("expected tool error inside CallToolResult, got transport err: %v", err)
	}
	if !errRes.IsError {
		t.Fatalf("expected IsError=true for out-of-range page")
	}
}
