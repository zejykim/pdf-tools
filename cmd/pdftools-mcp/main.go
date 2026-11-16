package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	mcpserver "github.com/jinyo/pdftools/internal/mcp"
)

func main() {
	useStdio := flag.Bool("stdio", false, "stdio 모드로 MCP 서버 실행 (기본값)")
	useHTTP := flag.Bool("http", false, "HTTP 모드로 MCP 서버 실행")
	port := flag.Int("port", 8765, "HTTP 모드 포트 번호")
	flag.Parse()

	if *useHTTP {
		mgr := mcpserver.NewHTTPManager()
		if err := mgr.Start(*port); err != nil {
			fmt.Fprintf(os.Stderr, "HTTP MCP 서버 시작 실패: %v\n", err)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "PdfTools MCP HTTP 서버 실행 중: http://%s/mcp (SSE: /sse)\n", mgr.Addr())

		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		<-sigCh

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = mgr.Stop(ctx)
		return
	}

	_ = *useStdio
	if err := mcpserver.ServeStdio(); err != nil {
		fmt.Fprintf(os.Stderr, "stdio MCP 서버 오류: %v\n", err)
		os.Exit(1)
	}
}

