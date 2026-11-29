package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/zejykim/pdf-tools"
	mcpserver "github.com/zejykim/pdf-tools/internal/mcp"
	"github.com/zejykim/pdf-tools/internal/pdf"
)

// FileItem represents lightweight metadata for a PDF or image file displayed in the GUI.
type FileItem struct {
	Path          string `json:"path"`
	FileName      string `json:"file_name"`
	Kind          string `json:"kind"` // "pdf" or "image"
	FileSizeBytes int64  `json:"file_size_bytes"`
	PageCount     int    `json:"page_count,omitempty"`
	SizeLabel     string `json:"size_label"`
	Encrypted     bool   `json:"encrypted,omitempty"`
	NeedsPassword bool   `json:"needs_password,omitempty"`
	WrongPassword bool   `json:"wrong_password,omitempty"`
	Error         string `json:"error,omitempty"`
}

// App provides backend operations and HTTP API handlers for the Wails v3 GUI.
type App struct {
	version  string
	wailsApp *application.App
	win      *application.WebviewWindow
	mcpHTTP  *mcpserver.HTTPManager
	mcpPort  int
}

// NewApp creates an App instance without disk settings persistence (useful for isolated tests).
func NewApp(version string) *App {
	return &App{
		version: version,
		mcpHTTP: mcpserver.NewHTTPManager(version),
		mcpPort: mcpserver.DefaultHTTPPort,
	}
}

// NewDesktopApp creates an App instance that persists MCP HTTP settings under the user config directory.
func NewDesktopApp(version string) *App {
	return &App{
		version: version,
		mcpHTTP: mcpserver.NewHTTPManagerWithSettings(version, mcpserver.DefaultSettingsPath()),
		mcpPort: mcpserver.DefaultHTTPPort,
	}
}

// InitMCPFromDisk restores persisted MCP HTTP configuration and starts the server if enabled.
func (a *App) InitMCPFromDisk() mcpserver.HTTPStatus {
	st := a.mcpHTTP.InitFromDisk()
	a.mcpPort = st.Port
	return st
}

// SetDesktop attaches the Wails v3 application and main window handles for native dialogs.
func (a *App) SetDesktop(wailsApp *application.App, win *application.WebviewWindow) {
	a.wailsApp = wailsApp
	a.win = win
}

func (a *App) shutdown() {
	stopCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = a.mcpHTTP.Stop(stopCtx)
	_ = pdf.CloseRenderer()
}

// APIHandler exposes all GUI backend operations over the Wails v3 in-process AssetServer HTTP bridge.
func (a *App) APIHandler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/about", func(w http.ResponseWriter, _ *http.Request) {
		writeAPIJSON(w, http.StatusOK, map[string]any{
			"name":        "PDF Tools",
			"version":     a.version,
			"description": "경량 PDF 편집·변환 도구",
			"developer":   "Vibe-coded by Kim Jinyoung.",
		})
	})

	mux.HandleFunc("GET /api/appicon.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write(pdftools.AppIcon)
	})

	mux.HandleFunc("GET /api/licenses", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(pdftools.ThirdPartyLicenses))
	})

	mux.HandleFunc("POST /api/select-files", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Mode string `json:"mode"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAPIError(w, http.StatusBadRequest, "잘못된 요청 형식입니다")
			return
		}
		items, err := a.SelectFiles(req.Mode)
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if items == nil {
			items = []FileItem{}
		}
		writeAPIJSON(w, http.StatusOK, items)
	})

	mux.HandleFunc("POST /api/inspect-pdf", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path     string `json:"path"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAPIError(w, http.StatusBadRequest, "잘못된 요청 형식입니다")
			return
		}
		item := a.inspectPDF(r.Context(), req.Path, req.Password)
		writeAPIJSON(w, http.StatusOK, item)
	})

	mux.HandleFunc("POST /api/merge", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Inputs     []pdf.MergeInput `json:"inputs"`
			OutputName string           `json:"output_name"`
			Password   string           `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAPIError(w, http.StatusBadRequest, "잘못된 요청 형식입니다")
			return
		}
		res, err := a.mergePDFsWithRangesContext(r.Context(), req.Inputs, req.OutputName, req.Password)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeAPIJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("POST /api/delete", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			InputPath string `json:"input_path"`
			Pages     string `json:"pages"`
			Overwrite bool   `json:"overwrite"`
			Password  string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAPIError(w, http.StatusBadRequest, "잘못된 요청 형식입니다")
			return
		}
		res, err := pdf.DeletePagesContext(r.Context(), req.InputPath, req.Pages, "", req.Overwrite, req.Password)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeAPIJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("POST /api/extract", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			InputPath string `json:"input_path"`
			Pages     string `json:"pages"`
			Split     bool   `json:"split"`
			Password  string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAPIError(w, http.StatusBadRequest, "잘못된 요청 형식입니다")
			return
		}
		res, err := pdf.ExtractPagesContext(r.Context(), req.InputPath, req.Pages, req.Split, "", false, req.Password)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeAPIJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("POST /api/rotate", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			InputPath string `json:"input_path"`
			Angle     int    `json:"angle"`
			Pages     string `json:"pages"`
			Overwrite bool   `json:"overwrite"`
			Password  string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAPIError(w, http.StatusBadRequest, "잘못된 요청 형식입니다")
			return
		}
		res, err := pdf.RotatePagesContext(r.Context(), req.InputPath, req.Angle, req.Pages, "", req.Overwrite, req.Password)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeAPIJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("POST /api/reorder", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			InputPath string `json:"input_path"`
			Order     string `json:"order"`
			Overwrite bool   `json:"overwrite"`
			Password  string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAPIError(w, http.StatusBadRequest, "잘못된 요청 형식입니다")
			return
		}
		res, err := pdf.ReorderPagesContext(r.Context(), req.InputPath, req.Order, "", req.Overwrite, req.Password)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeAPIJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("POST /api/pdf-to-images", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			InputPath string `json:"input_path"`
			Pages     string `json:"pages"`
			Format    string `json:"format"`
			DPI       int    `json:"dpi"`
			Password  string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAPIError(w, http.StatusBadRequest, "잘못된 요청 형식입니다")
			return
		}
		res, err := pdf.PDFToImagesContext(r.Context(), req.InputPath, req.Pages, req.Format, req.DPI, "", false, req.Password)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeAPIJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("POST /api/images-to-pdf", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			InputPaths []string `json:"input_paths"`
			PageSize   string   `json:"page_size"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAPIError(w, http.StatusBadRequest, "잘못된 요청 형식입니다")
			return
		}
		res, err := pdf.ImagesToPDFContext(r.Context(), req.InputPaths, req.PageSize, "", false)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeAPIJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("GET /api/mcp/status", func(w http.ResponseWriter, _ *http.Request) {
		writeAPIJSON(w, http.StatusOK, a.GetMCPStatus())
	})

	mux.HandleFunc("POST /api/mcp/config", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Enabled bool `json:"enabled"`
			Port    int  `json:"port"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAPIError(w, http.StatusBadRequest, "잘못된 MCP 설정 요청 형식입니다")
			return
		}
		// Intentionally return HTTP 200 with HTTPStatus (errors reported via st.Error)
		// so the GUI switch, port field, and endpoint stay synchronized with actual server state.
		st, _ := a.ConfigureMCPHTTP(req.Enabled, req.Port)
		writeAPIJSON(w, http.StatusOK, st)
	})

	mux.HandleFunc("POST /api/mcp/toggle", func(w http.ResponseWriter, _ *http.Request) {
		writeAPIJSON(w, http.StatusOK, a.ToggleMCPHTTP())
	})

	mux.HandleFunc("POST /api/reveal", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAPIError(w, http.StatusBadRequest, "잘못된 요청 형식입니다")
			return
		}
		if err := a.RevealInExplorer(req.Path); err != nil {
			writeAPIError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeAPIJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	return mux
}

func writeAPIJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeAPIError(w http.ResponseWriter, status int, msg string) {
	writeAPIJSON(w, status, map[string]string{"error": msg})
}

// InspectFiles extracts lightweight metadata for dropped or selected files.
func (a *App) InspectFiles(paths []string) []FileItem {
	items := make([]FileItem, 0, len(paths))
	for _, p := range paths {
		ext := strings.ToLower(filepath.Ext(p))
		switch ext {
		case ".pdf":
			items = append(items, a.inspectPDF(context.Background(), p, ""))
		case ".png", ".jpg", ".jpeg":
			info, err := pdf.GetImageInfo(p)
			if err != nil {
				items = append(items, FileItem{
					Path:     p,
					FileName: filepath.Base(p),
					Kind:     "image",
					Error:    err.Error(),
				})
				continue
			}
			items = append(items, FileItem{
				Path:          info.Path,
				FileName:      info.FileName,
				Kind:          "image",
				FileSizeBytes: info.FileSizeBytes,
				SizeLabel:     fmt.Sprintf("%dx%d · %s", info.Width, info.Height, info.Format),
			})
		}
	}
	return items
}

func (a *App) inspectPDF(ctx context.Context, path, password string) FileItem {
	absPath := pdf.NormalizeAbsPath(path)
	if absPath == "" {
		absPath = path
	}
	stat, statErr := os.Stat(absPath)
	var sizeBytes int64
	if statErr == nil {
		sizeBytes = stat.Size()
	}

	info, err := pdf.GetPDFInfoContext(ctx, absPath, password)
	if err != nil {
		wrongPw := errors.Is(err, pdf.ErrWrongPassword)
		needsPw := errors.Is(err, pdf.ErrPasswordRequired) || wrongPw
		sizeLabel := ""
		if wrongPw {
			sizeLabel = "암호가 올바르지 않습니다"
		} else if needsPw {
			sizeLabel = "암호 확인 필요"
		}
		return FileItem{
			Path:          absPath,
			FileName:      filepath.Base(absPath),
			Kind:          "pdf",
			FileSizeBytes: sizeBytes,
			Encrypted:     needsPw,
			NeedsPassword: needsPw,
			WrongPassword: wrongPw,
			SizeLabel:     sizeLabel,
			Error:         err.Error(),
		}
	}

	label := ""
	if len(info.PageSizes) > 0 {
		label = info.PageSizes[0].Label
	}
	return FileItem{
		Path:          info.Path,
		FileName:      info.FileName,
		Kind:          "pdf",
		FileSizeBytes: info.FileSizeBytes,
		PageCount:     info.PageCount,
		SizeLabel:     label,
		Encrypted:     info.Encrypted,
	}
}

// InspectPDFWithPassword re-reads a PDF file's metadata using the supplied password.
func (a *App) InspectPDFWithPassword(path, password string) FileItem {
	return a.inspectPDF(context.Background(), path, password)
}

// SelectFiles opens a native file picker filtered for the requested mode ("pdf-multi", "pdf-single", or "image").
func (a *App) SelectFiles(mode string) ([]FileItem, error) {
	if a.wailsApp == nil {
		return nil, fmt.Errorf("데스크톱 앱 컨텍스트가 초기화되지 않았습니다")
	}

	dlg := a.wailsApp.Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false)
	if a.win != nil {
		dlg.AttachToWindow(a.win)
	}

	switch mode {
	case "image":
		dlg.SetTitle("이미지 파일 선택").AddFilter("이미지 파일 (*.png;*.jpg;*.jpeg)", "*.png;*.jpg;*.jpeg")
		paths, err := dlg.PromptForMultipleSelection()
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		return a.InspectFiles(paths), nil
	case "pdf-multi":
		dlg.SetTitle("합칠 PDF 파일 선택").AddFilter("PDF 문서 (*.pdf)", "*.pdf")
		paths, err := dlg.PromptForMultipleSelection()
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		return a.InspectFiles(paths), nil
	default:
		dlg.SetTitle("PDF 파일 선택").AddFilter("PDF 문서 (*.pdf)", "*.pdf")
		p, err := dlg.PromptForSingleSelection()
		if err != nil || p == "" {
			return nil, err
		}
		return a.InspectFiles([]string{p}), nil
	}
}

// MergePDFs merges multiple PDFs into one output file (all pages).
func (a *App) MergePDFs(inputPaths []string, outputName, password string) (*pdf.MergeResult, error) {
	inputs := make([]pdf.MergeInput, len(inputPaths))
	for i, p := range inputPaths {
		inputs[i] = pdf.MergeInput{Path: p, Pages: "all"}
	}
	return a.MergePDFsWithRanges(inputs, outputName, password)
}

// MergePDFsWithRanges merges multiple PDFs using optional per-file page selections.
func (a *App) MergePDFsWithRanges(inputs []pdf.MergeInput, outputName, password string) (*pdf.MergeResult, error) {
	return a.mergePDFsWithRangesContext(context.Background(), inputs, outputName, password)
}

func (a *App) mergePDFsWithRangesContext(ctx context.Context, inputs []pdf.MergeInput, outputName, password string) (*pdf.MergeResult, error) {
	if len(inputs) < 2 {
		return nil, fmt.Errorf("합치려면 최소 2개의 PDF 파일이 필요합니다")
	}
	outPath := ""
	trimmed := strings.TrimSpace(outputName)
	if trimmed != "" {
		if !strings.HasSuffix(strings.ToLower(trimmed), ".pdf") {
			trimmed += ".pdf"
		}
		if filepath.IsAbs(trimmed) {
			outPath = trimmed
		} else {
			outPath = filepath.Join(filepath.Dir(pdf.NormalizeAbsPath(inputs[0].Path)), trimmed)
		}
	}
	return pdf.MergePDFsWithPagesContext(ctx, inputs, outPath, false, password)
}

// DeletePages removes selected pages from a PDF.
func (a *App) DeletePages(inputPath, pagesExpr string, overwrite bool, password string) (*pdf.DeleteResult, error) {
	return pdf.DeletePages(inputPath, pagesExpr, "", overwrite, password)
}

// ExtractPages extracts selected pages into one PDF or per-page PDFs.
func (a *App) ExtractPages(inputPath, pagesExpr string, split bool, password string) (*pdf.ExtractResult, error) {
	return pdf.ExtractPages(inputPath, pagesExpr, split, "", password)
}

// RotatePages rotates selected pages clockwise by 90, 180, or 270 degrees.
func (a *App) RotatePages(inputPath string, angle int, pagesExpr string, overwrite bool, password string) (*pdf.RotateResult, error) {
	return pdf.RotatePages(inputPath, angle, pagesExpr, "", overwrite, password)
}

// ReorderPages reorders pages according to orderExpr.
func (a *App) ReorderPages(inputPath, orderExpr string, overwrite bool, password string) (*pdf.ReorderResult, error) {
	return pdf.ReorderPages(inputPath, orderExpr, "", overwrite, password)
}

// PDFToImages renders selected PDF pages to PNG or JPG using embedded PDFium WASM.
func (a *App) PDFToImages(inputPath, pagesExpr, format string, dpi int, password string) (*pdf.PDFToImagesResult, error) {
	return pdf.PDFToImages(inputPath, pagesExpr, format, dpi, "", password)
}

// ImagesToPDF creates a PDF from multiple PNG/JPG images.
func (a *App) ImagesToPDF(inputPaths []string, pageSize string) (*pdf.ImagesToPDFResult, error) {
	return pdf.ImagesToPDF(inputPaths, pageSize, "")
}

// GetMCPStatus returns the current state of the embedded Streamable HTTP MCP server.
func (a *App) GetMCPStatus() mcpserver.HTTPStatus {
	return a.mcpHTTP.Status()
}

// ConfigureMCPHTTP updates enabled state and listening port of the embedded Streamable HTTP MCP server.
func (a *App) ConfigureMCPHTTP(enabled bool, port int) (mcpserver.HTTPStatus, error) {
	st, err := a.mcpHTTP.Configure(enabled, port)
	if err == nil && st.Port > 0 {
		a.mcpPort = st.Port
	}
	return st, err
}

// ToggleMCPHTTP turns the embedded Streamable HTTP MCP server ON or OFF using the current port.
func (a *App) ToggleMCPHTTP() mcpserver.HTTPStatus {
	cur := a.mcpHTTP.Status()
	port := cur.Port
	if port <= 0 {
		port = a.mcpPort
	}
	st, _ := a.mcpHTTP.Configure(!cur.Running, port)
	return st
}

// RevealInExplorer opens Windows Explorer highlighting the generated file or directory.
func (a *App) RevealInExplorer(targetPath string) error {
	if strings.TrimSpace(targetPath) == "" {
		return nil
	}
	abs := pdf.NormalizeAbsPath(targetPath)
	info, err := os.Stat(abs)
	if err != nil {
		return fmt.Errorf("경로를 찾을 수 없습니다: %s", abs)
	}
	if info.IsDir() {
		return exec.Command("explorer.exe", abs).Start()
	}
	return exec.Command("explorer.exe", "/select,"+abs).Start()
}
