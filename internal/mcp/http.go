package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/mark3labs/mcp-go/server"
)

// HTTPManager manages a localhost HTTP MCP server supporting both Streamable HTTP (/mcp) and SSE (/sse).
type HTTPManager struct {
	mu         sync.Mutex
	httpSrv    *http.Server
	streamSrv  *server.StreamableHTTPServer
	sseSrv     *server.SSEServer
	addr       string
	running    bool
}

// NewHTTPManager constructs a new HTTPManager.
func NewHTTPManager() *HTTPManager {
	return &HTTPManager{}
}

// NewHTTPHandler constructs the HTTP handler (/mcp, /sse, /message, /health) for testing or embedding.
func NewHTTPHandler(addr string) (http.Handler, *server.StreamableHTTPServer, *server.SSEServer) {
	mcpSrv := NewServer()
	streamSrv := server.NewStreamableHTTPServer(mcpSrv)
	sseSrv := server.NewSSEServer(mcpSrv)

	mux := http.NewServeMux()
	mux.Handle("/mcp", streamSrv)
	mux.Handle("/sse", sseSrv.SSEHandler())
	mux.Handle("/message", sseSrv.MessageHandler())
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":  "ok",
			"service": "pdftools-mcp",
			"addr":    addr,
		})
	})
	return mux, streamSrv, sseSrv
}

// Start binds 127.0.0.1:<port> and starts serving MCP requests asynchronously.
func (m *HTTPManager) Start(port int) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.running {
		return nil
	}
	if port <= 0 || port > 65535 {
		return fmt.Errorf("유효하지 않은 포트 번호입니다: %d", port)
	}

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("포트 %d 바인딩 실패: %w", port, err)
	}

	mux, streamSrv, sseSrv := NewHTTPHandler(addr)

	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	m.httpSrv = srv
	m.streamSrv = streamSrv
	m.sseSrv = sseSrv
	m.addr = addr
	m.running = true

	go func() {
		err := srv.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			m.mu.Lock()
			m.running = false
			m.mu.Unlock()
		}
	}()

	return nil
}

// Stop gracefully shuts down the running HTTP MCP server.
func (m *HTTPManager) Stop(ctx context.Context) error {
	m.mu.Lock()
	if !m.running {
		m.mu.Unlock()
		return nil
	}
	srv := m.httpSrv
	streamSrv := m.streamSrv
	sseSrv := m.sseSrv
	m.running = false
	m.httpSrv = nil
	m.streamSrv = nil
	m.sseSrv = nil
	m.addr = ""
	m.mu.Unlock()

	if streamSrv != nil {
		streamSrv.CloseSessions(ctx)
	}
	if sseSrv != nil {
		_ = sseSrv.Shutdown(ctx)
	}
	if srv != nil {
		return srv.Shutdown(ctx)
	}
	return nil
}

// IsRunning reports whether the HTTP server is currently active.
func (m *HTTPManager) IsRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running
}

// Addr returns the listening address (e.g. "127.0.0.1:8765") when running.
func (m *HTTPManager) Addr() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.addr
}
