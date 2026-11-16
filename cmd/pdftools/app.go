package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	mcpserver "github.com/jinyo/pdftools/internal/mcp"
	"github.com/jinyo/pdftools/internal/pdf"
	"github.com/wailsapp/wails/v2/pkg/runtime"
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
	Error         string `json:"error,omitempty"`
}

// MCPStatus reports the state of the embedded HTTP MCP server.
type MCPStatus struct {
	Running bool   `json:"running"`
	Addr    string `json:"addr"`
	Error   string `json:"error,omitempty"`
}

// App provides backend bindings for the Wails v2 GUI.
type App struct {
	ctx     context.Context
	mcpHTTP *mcpserver.HTTPManager
	mcpPort int
	mcpErr  string
}

// NewApp creates an App instance with the default HTTP MCP port (8765).
func NewApp() *App {
	return &App{
		mcpHTTP: mcpserver.NewHTTPManager(),
		mcpPort: 8765,
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	runtime.OnFileDrop(ctx, func(x, y int, paths []string) {
		items := a.InspectFiles(paths)
		runtime.EventsEmit(ctx, "files-dropped", items)
	})
}

func (a *App) shutdown(ctx context.Context) {
	stopCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_ = a.mcpHTTP.Stop(stopCtx)
}

// InspectFiles extracts lightweight metadata for dropped or selected files.
func (a *App) InspectFiles(paths []string) []FileItem {
	items := make([]FileItem, 0, len(paths))
	for _, p := range paths {
		ext := strings.ToLower(filepath.Ext(p))
		switch ext {
		case ".pdf":
			items = append(items, a.inspectPDF(p, ""))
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

func (a *App) inspectPDF(path, password string) FileItem {
	absPath, err := filepath.Abs(path)
	if err != nil {
		absPath = path
	}
	stat, statErr := os.Stat(absPath)
	var sizeBytes int64
	if statErr == nil {
		sizeBytes = stat.Size()
	}

	info, err := pdf.GetPDFInfo(absPath, password)
	if err != nil {
		errLower := strings.ToLower(err.Error())
		needsPw := strings.Contains(errLower, "password") || strings.Contains(errLower, "encrypt")
		return FileItem{
			Path:          absPath,
			FileName:      filepath.Base(absPath),
			Kind:          "pdf",
			FileSizeBytes: sizeBytes,
			Encrypted:     needsPw,
			NeedsPassword: needsPw,
			SizeLabel:     "암호 확인 필요",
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
	return a.inspectPDF(path, password)
}

// SelectFiles opens a native Windows file picker filtered for the requested mode ("pdf-multi", "pdf-single", or "image").
func (a *App) SelectFiles(mode string) ([]FileItem, error) {
	switch mode {
	case "image":
		paths, err := runtime.OpenMultipleFilesDialog(a.ctx, runtime.OpenDialogOptions{
			Title: "이미지 파일 선택",
			Filters: []runtime.FileFilter{
				{DisplayName: "이미지 파일 (*.png;*.jpg;*.jpeg)", Pattern: "*.png;*.jpg;*.jpeg"},
			},
		})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		return a.InspectFiles(paths), nil
	case "pdf-multi":
		paths, err := runtime.OpenMultipleFilesDialog(a.ctx, runtime.OpenDialogOptions{
			Title: "합칠 PDF 파일 선택",
			Filters: []runtime.FileFilter{
				{DisplayName: "PDF 문서 (*.pdf)", Pattern: "*.pdf"},
			},
		})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		return a.InspectFiles(paths), nil
	default:
		p, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
			Title: "PDF 파일 선택",
			Filters: []runtime.FileFilter{
				{DisplayName: "PDF 문서 (*.pdf)", Pattern: "*.pdf"},
			},
		})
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
			outPath = pdf.UniqueFilePath(filepath.Join(filepath.Dir(inputs[0].Path), trimmed))
		}
	}
	return pdf.MergePDFsWithPages(inputs, outPath, password)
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

// PDFToImages renders selected PDF pages to PNG or JPG using dist/lib/pdfium.dll.
func (a *App) PDFToImages(inputPath, pagesExpr, format string, dpi int, password string) (*pdf.PDFToImagesResult, error) {
	return pdf.PDFToImages(inputPath, pagesExpr, format, dpi, "", password)
}

// ImagesToPDF creates a PDF from multiple PNG/JPG images.
func (a *App) ImagesToPDF(inputPaths []string, pageSize string) (*pdf.ImagesToPDFResult, error) {
	return pdf.ImagesToPDF(inputPaths, pageSize, "")
}

// GetMCPStatus returns the current state of the embedded HTTP MCP server.
func (a *App) GetMCPStatus() MCPStatus {
	return MCPStatus{
		Running: a.mcpHTTP.IsRunning(),
		Addr:    a.mcpHTTP.Addr(),
		Error:   a.mcpErr,
	}
}

// ToggleMCPHTTP turns the embedded HTTP MCP server ON or OFF.
func (a *App) ToggleMCPHTTP() MCPStatus {
	a.mcpErr = ""
	if a.mcpHTTP.IsRunning() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := a.mcpHTTP.Stop(ctx); err != nil {
			a.mcpErr = err.Error()
		}
	} else {
		if err := a.mcpHTTP.Start(a.mcpPort); err != nil {
			a.mcpErr = err.Error()
		}
	}
	return a.GetMCPStatus()
}

// RevealInExplorer opens Windows Explorer highlighting the generated file or directory.
func (a *App) RevealInExplorer(targetPath string) error {
	if targetPath == "" {
		return nil
	}
	abs, err := filepath.Abs(targetPath)
	if err != nil {
		abs = targetPath
	}
	info, err := os.Stat(abs)
	if err == nil && info.IsDir() {
		return exec.Command("explorer.exe", abs).Start()
	}
	return exec.Command("explorer.exe", "/select,"+abs).Start()
}

