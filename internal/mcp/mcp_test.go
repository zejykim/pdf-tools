package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPHandlerEndpoints(t *testing.T) {
	handler, streamSrv, sseSrv := NewHTTPHandler("127.0.0.1:8765")
	defer func() {
		streamSrv.CloseSessions(context.Background())
		_ = sseSrv.Shutdown(context.Background())
	}()

	// 1. Test /health
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"ok"`) {
		t.Fatalf("unexpected /health response (%d): %s", w.Code, w.Body.String())
	}

	// 2. Test /mcp initialize
	initPayload := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "test", "version": "1.0"},
		},
	}
	raw, _ := json.Marshal(initPayload)
	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(raw))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Accept", "application/json, text/event-stream")
	handler.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK || !strings.Contains(w2.Body.String(), "pdftools") {
		t.Fatalf("unexpected /mcp response (%d): %s", w2.Code, w2.Body.String())
	}
}
