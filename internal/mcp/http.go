package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zejykim/pdf-tools/internal/pdf"
)

const (
	// DefaultHTTPPort is the default localhost port for the embedded Streamable HTTP MCP server.
	DefaultHTTPPort     = 8765
	defaultMaxBodyBytes = int64(10 << 20) // 10 MiB
)

// HTTPStatus describes the current state, port, and endpoints of the HTTP MCP server.
type HTTPStatus struct {
	Enabled  bool   `json:"enabled"`
	Running  bool   `json:"running"`
	Port     int    `json:"port"`
	Endpoint string `json:"endpoint"`
	Health   string `json:"health"`
	Addr     string `json:"addr,omitempty"`
	Error    string `json:"error,omitempty"`
}

type persistedHTTPSettings struct {
	Enabled bool `json:"enabled"`
	Port    int  `json:"port"`
}

// HTTPManager manages a localhost Streamable HTTP MCP server (/mcp) and optional persisted settings.
type HTTPManager struct {
	opMu         sync.Mutex
	mu           sync.RWMutex
	version      string
	settingsPath string

	enabled bool
	running bool
	port    int
	addr    string
	lastErr string
	httpSrv *http.Server
}

// DefaultSettingsPath returns the per-user config path (<ConfigDir>/pdf-tools/mcp_settings.json).
func DefaultSettingsPath() string {
	cfgDir, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(cfgDir) == "" {
		return ""
	}
	return filepath.Join(cfgDir, "pdf-tools", "mcp_settings.json")
}

// NewHTTPManager constructs a new HTTPManager without disk persistence.
func NewHTTPManager(version string) *HTTPManager {
	return NewHTTPManagerWithSettings(version, "")
}

// NewHTTPManagerWithSettings constructs an HTTPManager that persists enabled/port to settingsPath.
func NewHTTPManagerWithSettings(version, settingsPath string) *HTTPManager {
	v := strings.TrimSpace(version)
	if v == "" {
		v = "dev"
	}
	return &HTTPManager{
		version:      v,
		settingsPath: strings.TrimSpace(settingsPath),
		port:         DefaultHTTPPort,
	}
}

// NewHTTPHandler constructs the Streamable HTTP handler (/mcp and GET /health).
func NewHTTPHandler(version, addr string) http.Handler {
	v := strings.TrimSpace(version)
	if v == "" {
		v = "dev"
	}

	mcpSrv := NewServer(v)
	streamHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return mcpSrv
	}, &mcp.StreamableHTTPOptions{
		Logger:              slog.Default(),
		MaxRequestBodyBytes: defaultMaxBodyBytes,
	})

	protectedStreamHandler := http.NewCrossOriginProtection().Handler(streamHandler)

	mux := http.NewServeMux()
	mux.Handle("/mcp", protectedStreamHandler)
	mux.Handle("/mcp/", protectedStreamHandler)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":  "ok",
			"service": "pdftools-mcp",
			"version": v,
			"addr":    addr,
		})
	})
	return mux
}

// InitFromDisk loads persisted settings (if present) and starts the HTTP MCP server if enabled.
func (m *HTTPManager) InitFromDisk() HTTPStatus {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	if m.settingsPath == "" {
		return m.Status()
	}
	raw, err := os.ReadFile(m.settingsPath)
	if err != nil {
		return m.Status()
	}

	var cfg persistedHTTPSettings
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return m.Status()
	}

	port := cfg.Port
	if port < 1 || port > 65535 {
		port = DefaultHTTPPort
	}

	m.mu.Lock()
	m.enabled = cfg.Enabled
	m.port = port
	m.lastErr = ""
	m.mu.Unlock()

	if cfg.Enabled {
		if err := m.startAddrLocked(fmt.Sprintf("127.0.0.1:%d", port), port); err != nil {
			m.mu.Lock()
			m.running = false
			m.lastErr = err.Error()
			m.mu.Unlock()
			slog.Warn("failed to auto-start embedded MCP HTTP server", "port", port, "error", err)
		}
	}
	return m.Status()
}

// Status returns a snapshot of the HTTP MCP server state and endpoints.
func (m *HTTPManager) Status() HTTPStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()

	port := m.port
	if port < 1 || port > 65535 {
		port = DefaultHTTPPort
	}
	return HTTPStatus{
		Enabled:  m.enabled,
		Running:  m.running,
		Port:     port,
		Endpoint: fmt.Sprintf("http://127.0.0.1:%d/mcp", port),
		Health:   fmt.Sprintf("http://127.0.0.1:%d/health", port),
		Addr:     m.addr,
		Error:    m.lastErr,
	}
}

// Configure updates enabled state and listening port and persists the configuration.
func (m *HTTPManager) Configure(enabled bool, port int) (HTTPStatus, error) {
	if port < 1 || port > 65535 {
		err := fmt.Errorf("포트 번호는 1~65535 사이여야 합니다 (입력: %d)", port)
		m.mu.Lock()
		m.lastErr = err.Error()
		m.mu.Unlock()
		return m.Status(), err
	}

	m.opMu.Lock()
	defer m.opMu.Unlock()

	if !enabled {
		stopCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = m.stopLocked(stopCtx)
		cancel()

		m.mu.Lock()
		m.enabled = false
		m.running = false
		m.port = port
		m.addr = ""
		m.lastErr = ""
		m.mu.Unlock()

		if err := m.saveSettingsLocked(false, port); err != nil {
			slog.Warn("failed to save MCP HTTP settings", "error", err)
		}
		return m.Status(), nil
	}

	m.mu.RLock()
	samePortRunning := m.running && m.httpSrv != nil && m.port == port
	m.mu.RUnlock()
	if samePortRunning {
		m.mu.Lock()
		m.enabled = true
		m.lastErr = ""
		m.mu.Unlock()
		if err := m.saveSettingsLocked(true, port); err != nil {
			slog.Warn("failed to save MCP HTTP settings", "error", err)
		}
		return m.Status(), nil
	}

	stopCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	_ = m.stopLocked(stopCtx)
	cancel()

	if err := m.startAddrLocked(fmt.Sprintf("127.0.0.1:%d", port), port); err != nil {
		m.mu.Lock()
		m.enabled = false
		m.running = false
		m.port = port
		m.addr = ""
		m.lastErr = err.Error()
		m.mu.Unlock()
		return m.Status(), err
	}

	m.mu.Lock()
	m.enabled = true
	m.port = port
	m.lastErr = ""
	m.mu.Unlock()

	if err := m.saveSettingsLocked(true, port); err != nil {
		slog.Warn("failed to save MCP HTTP settings", "error", err)
	}
	return m.Status(), nil
}

// Start binds 127.0.0.1:<port> and starts serving Streamable HTTP MCP requests.
func (m *HTTPManager) Start(port int) error {
	if port <= 0 || port > 65535 {
		return fmt.Errorf("유효하지 않은 포트 번호입니다 (%d): 1~65535 범위여야 합니다", port)
	}
	return m.startAddrInternal(fmt.Sprintf("127.0.0.1:%d", port), port)
}

// StartAddr binds the specified TCP address and starts serving Streamable HTTP MCP requests.
func (m *HTTPManager) StartAddr(addr string) error {
	port := DefaultHTTPPort
	if _, portStr, err := net.SplitHostPort(addr); err == nil {
		var p int
		if _, scanErr := fmt.Sscanf(portStr, "%d", &p); scanErr == nil && p > 0 && p <= 65535 {
			port = p
		}
	}
	return m.startAddrInternal(addr, port)
}

func (m *HTTPManager) startAddrInternal(addr string, port int) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.RLock()
	alreadyRunning := m.running
	m.mu.RUnlock()
	if alreadyRunning {
		return nil
	}
	if err := m.startAddrLocked(addr, port); err != nil {
		m.mu.Lock()
		m.lastErr = err.Error()
		m.mu.Unlock()
		return err
	}
	m.mu.Lock()
	m.enabled = true
	m.port = port
	m.lastErr = ""
	m.mu.Unlock()
	return nil
}

func (m *HTTPManager) startAddrLocked(addr string, port int) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("포트 %d 바인딩 실패 (%s): %w", port, addr, err)
	}

	boundAddr := ln.Addr().String()
	handler := NewHTTPHandler(m.version, boundAddr)
	srv := &http.Server{
		Addr:              boundAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	m.mu.Lock()
	m.httpSrv = srv
	m.addr = boundAddr
	m.port = port
	m.running = true
	m.lastErr = ""
	m.mu.Unlock()

	go func(s *http.Server) {
		err := s.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("MCP HTTP server stopped unexpectedly", "error", err)
			m.mu.Lock()
			if m.httpSrv == s {
				m.running = false
				m.lastErr = err.Error()
			}
			m.mu.Unlock()
		}
	}(srv)

	return nil
}

// Stop gracefully shuts down the running HTTP MCP server.
func (m *HTTPManager) Stop(ctx context.Context) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	return m.stopLocked(ctx)
}

func (m *HTTPManager) stopLocked(ctx context.Context) error {
	m.mu.Lock()
	if !m.running {
		m.enabled = false
		m.mu.Unlock()
		return nil
	}
	srv := m.httpSrv
	m.enabled = false
	m.running = false
	m.httpSrv = nil
	m.addr = ""
	m.mu.Unlock()

	if srv != nil {
		return srv.Shutdown(ctx)
	}
	return nil
}

// IsRunning reports whether the HTTP server is currently active.
func (m *HTTPManager) IsRunning() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.running
}

// Addr returns the listening address (e.g. "127.0.0.1:8765") when running.
func (m *HTTPManager) Addr() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.addr
}

func (m *HTTPManager) saveSettingsLocked(enabled bool, port int) error {
	if m.settingsPath == "" {
		return nil
	}
	dir := filepath.Dir(m.settingsPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	payload, err := json.MarshalIndent(persistedHTTPSettings{
		Enabled: enabled,
		Port:    port,
	}, "", "  ")
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, ".mcp-settings-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(append(payload, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := pdf.ReplaceFile(tmpPath, m.settingsPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}
