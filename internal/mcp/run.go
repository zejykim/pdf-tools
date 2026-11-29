package mcpserver

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zejykim/pdf-tools/internal/pdf"
)

// Run parses MCP subcommand CLI flags and serves MCP over stdio or Streamable HTTP (/mcp)
// without initializing any GUI runtime or writing anything other than JSON-RPC to stdout.
func Run(version string, args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var (
		useStdio    bool
		useHTTP     bool
		allowRemote bool
		host        string
		port        int
	)

	fs.BoolVar(&useStdio, "stdio", false, "stdio 모드로 MCP 서버 실행 (기본값)")
	fs.BoolVar(&useHTTP, "http", false, "Streamable HTTP 모드로 MCP 서버 실행")
	fs.BoolVar(&allowRemote, "allow-remote", false, "루프백 외 호스트 바인딩 허용 (인증 없음 — 신뢰된 네트워크 전용)")
	fs.StringVar(&host, "host", "127.0.0.1", "HTTP 모드 바인딩 호스트")
	fs.IntVar(&port, "port", 8765, "HTTP 모드 포트 번호")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if useStdio && useHTTP {
		return errors.New("mcp: --stdio와 --http는 동시에 지정할 수 없습니다")
	}

	if useHTTP {
		if port <= 0 || port > 65535 {
			return errors.New("유효하지 않은 포트 번호입니다 (1~65535)")
		}
		if !isLoopbackHost(host) {
			if !allowRemote {
				return errors.New("루프백이 아닌 호스트는 --allow-remote 지정이 필요합니다 (인증이 없으므로 신뢰된 네트워크에서만 사용하세요)")
			}
			slog.Warn("MCP HTTP server binding to non-loopback address without authentication", "host", host, "port", port)
		}
	}

	defer func() {
		if err := pdf.CloseRenderer(); err != nil {
			slog.Warn("failed to close PDF renderer", "error", err)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if useHTTP {
		addr := net.JoinHostPort(host, strconv.Itoa(port))
		mgr := NewHTTPManager(version)
		if err := mgr.StartAddr(addr); err != nil {
			return err
		}
		slog.Info("PdfTools MCP Streamable HTTP server listening",
			"version", version,
			"endpoint", "http://"+mgr.Addr()+"/mcp",
			"health", "http://"+mgr.Addr()+"/health",
		)

		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return mgr.Stop(shutCtx)
	}

	slog.Info("PdfTools MCP stdio server started", "version", version)
	srv := NewServer(version)
	return srv.Run(ctx, &mcp.StdioTransport{})
}

func isLoopbackHost(host string) bool {
	h := strings.TrimSpace(host)
	if h == "" || strings.EqualFold(h, "localhost") {
		return true
	}
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}
