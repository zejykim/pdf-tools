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
	"syscall"
	"time"

	"github.com/jinyo/pdftools/internal/pdf"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Run parses MCP subcommand CLI flags and serves MCP over stdio or Streamable HTTP (/mcp)
// without initializing any GUI runtime or writing anything other than JSON-RPC to stdout.
func Run(version string, args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var (
		useStdio bool
		useHTTP  bool
		host     string
		port     int
	)

	fs.BoolVar(&useStdio, "stdio", false, "stdio 모드로 MCP 서버 실행 (기본값)")
	fs.BoolVar(&useHTTP, "http", false, "Streamable HTTP 모드로 MCP 서버 실행")
	fs.StringVar(&host, "host", "127.0.0.1", "HTTP 모드 바인딩 호스트")
	fs.IntVar(&port, "port", 8765, "HTTP 모드 포트 번호")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if useStdio && useHTTP {
		return errors.New("mcp: --stdio와 --http는 동시에 지정할 수 없습니다")
	}

	defer func() {
		if err := pdf.CloseRenderer(); err != nil {
			slog.Warn("failed to close PDF renderer", "error", err)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if useHTTP {
		if port <= 0 || port > 65535 {
			return errors.New("유효하지 않은 포트 번호입니다 (1~65535)")
		}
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
