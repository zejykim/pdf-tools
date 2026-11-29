package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/zejykim/pdf-tools"
	mcpserver "github.com/zejykim/pdf-tools/internal/mcp"
)

// Version identifies the current PDF Tools application release.
const Version = "2.0.1"

func main() {
	// Always route logs to stderr so MCP --stdio stdout stays strictly JSON-RPC only.
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--version", "-v":
			fmt.Printf("pdf-tools %s\n", Version)
			return
		case "mcp":
			if err := mcpserver.Run(Version, os.Args[2:]); err != nil {
				slog.Error("mcp server failed", "error", err)
				os.Exit(1)
			}
			return
		}
	}

	distFS, err := pdftools.FrontendDistFS()
	if err != nil {
		slog.Error("failed to load embedded frontend assets", "error", err)
		os.Exit(1)
	}

	app := NewDesktopApp(Version)
	app.InitMCPFromDisk()

	assetHandler := application.AssetFileServerFS(distFS)
	apiHandler := app.APIHandler()

	combinedHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			apiHandler.ServeHTTP(w, r)
			return
		}
		assetHandler.ServeHTTP(w, r)
	})

	desktopLogger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelWarn,
	}))

	wailsApp := application.New(application.Options{
		Name:        "PDF Tools",
		Description: "경량 PDF 편집·변환 도구 (" + Version + ")",
		Icon:        pdftools.AppIcon,
		Logger:      desktopLogger,
		Assets: application.AssetOptions{
			Handler: combinedHandler,
		},
		OnShutdown: app.shutdown,
	})

	win := wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:              "PDF Tools",
		Width:              680,
		Height:             440,
		MinWidth:           580,
		MinHeight:          380,
		BackgroundColour:   application.NewRGB(248, 250, 252),
		EnableFileDrop:     true,
		UseApplicationMenu: false,
		Windows: application.WindowsWindow{
			DisableMenu: true,
			Theme:       application.SystemDefault,
		},
	})

	app.SetDesktop(wailsApp, win)

	win.OnWindowEvent(events.Common.WindowFilesDropped, func(event *application.WindowEvent) {
		paths := event.Context().DroppedFiles()
		if len(paths) == 0 {
			return
		}
		copied := append([]string(nil), paths...)
		go func() {
			items := app.InspectFiles(copied)
			win.EmitEvent("pdftools:files-dropped", items)
		}()
	})

	if err := wailsApp.Run(); err != nil {
		slog.Error("application exited with error", "error", err)
		os.Exit(1)
	}
}
