package pdf

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
)

const (
	DefaultDPI               = 150
	MinDPI                   = 72
	MaxDPI                   = 600
	MaxRenderPixels    int64 = 100_000_000
	DefaultIdleTimeout       = 60 * time.Second
)

// PDFToImagesResult summarizes pdf_to_images execution.
type PDFToImagesResult struct {
	OutputDir  string   `json:"output_dir"`
	ImagePaths []string `json:"image_paths"`
	Count      int      `json:"count"`
}

// RendererConfig configures the lazy Wazero PDFium worker pool.
type RendererConfig struct {
	MaxWorkers  int
	IdleTimeout time.Duration
	// FontsFS optionally mounts OFL-licensed fallback fonts read-only under /usr/share/fonts inside WASM.
	FontsFS fs.FS
	// DisableSystemFonts disables automatic read-only mounting of Windows system fonts (mainly for tests).
	DisableSystemFonts bool
}

// Renderer manages a lazy Wazero PDFium pool that releases WASM memory after IdleTimeout.
type Renderer struct {
	cfg       RendererConfig
	mu        sync.Mutex
	pool      pdfium.Pool
	active    int
	idleTimer *time.Timer
	closed    bool
}

var defaultRenderer = NewRenderer(RendererConfig{})

// NewRenderer creates a lazy Renderer that initializes Wazero on first use.
func NewRenderer(cfg RendererConfig) *Renderer {
	if cfg.MaxWorkers <= 0 {
		cfg.MaxWorkers = 1
	}
	if cfg.IdleTimeout < 0 {
		cfg.IdleTimeout = 0
	} else if cfg.IdleTimeout == 0 {
		cfg.IdleTimeout = DefaultIdleTimeout
	}
	return &Renderer{cfg: cfg}
}

// CloseRenderer closes the default shared WASM PDFium pool if initialized.
func CloseRenderer() error {
	return defaultRenderer.Close()
}

// Close stops the idle timer and closes the Wazero pool immediately.
func (r *Renderer) Close() error {
	r.mu.Lock()
	r.closed = true
	if r.idleTimer != nil {
		r.idleTimer.Stop()
		r.idleTimer = nil
	}
	pool := r.pool
	r.pool = nil
	r.mu.Unlock()

	if pool != nil {
		return pool.Close()
	}
	return nil
}

type writerOnly struct {
	io.Writer
}

// safeStderrWriter avoids passing an invalid *os.File to wazero's sysfs.NewStdioFile,
// which fails with ERROR_INVALID_HANDLE in Windows -H=windowsgui processes without a console.
func safeStderrWriter(f *os.File) io.Writer {
	if f == nil {
		return io.Discard
	}
	if _, err := f.Stat(); err != nil {
		return io.Discard
	}
	return writerOnly{Writer: f}
}

// shareFontsFS exposes a font directory or fs.FS as "fonts/" inside a single "/usr/share" mount
// so PDFium's internal stat("/usr/share/fonts/..") succeeds inside Wazero without EPERM.
type shareFontsFS struct {
	hostDir string
	fsys    fs.FS
}

func (s *shareFontsFS) Open(name string) (fs.File, error) {
	switch name {
	case ".":
		return &shareRootDir{}, nil
	case "fonts":
		if s.fsys != nil {
			return s.fsys.Open(".")
		}
		return &hostFontDir{dir: s.hostDir}, nil
	default:
		if !strings.HasPrefix(name, "fonts/") {
			return nil, fs.ErrNotExist
		}
		rel := strings.TrimPrefix(name, "fonts/")
		if rel == "" || rel == "." {
			if s.fsys != nil {
				return s.fsys.Open(".")
			}
			return &hostFontDir{dir: s.hostDir}, nil
		}
		if s.fsys != nil {
			return s.fsys.Open(rel)
		}
		cleanRel := filepath.Clean(filepath.FromSlash(rel))
		if filepath.IsAbs(cleanRel) || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
			return nil, fs.ErrPermission
		}
		return os.Open(filepath.Join(s.hostDir, cleanRel))
	}
}

type syntheticDirInfo struct{ name string }

func (i syntheticDirInfo) Name() string       { return i.name }
func (i syntheticDirInfo) Size() int64        { return 0 }
func (i syntheticDirInfo) Mode() fs.FileMode  { return fs.ModeDir | 0o555 }
func (i syntheticDirInfo) ModTime() time.Time { return time.Time{} }
func (i syntheticDirInfo) IsDir() bool        { return true }
func (i syntheticDirInfo) Sys() any           { return nil }

type syntheticDirEntry struct{ name string }

func (e syntheticDirEntry) Name() string               { return e.name }
func (e syntheticDirEntry) IsDir() bool                { return true }
func (e syntheticDirEntry) Type() fs.FileMode          { return fs.ModeDir }
func (e syntheticDirEntry) Info() (fs.FileInfo, error) { return syntheticDirInfo{e.name}, nil }

type shareRootDir struct {
	done bool
}

func (d *shareRootDir) Stat() (fs.FileInfo, error) { return syntheticDirInfo{"."}, nil }
func (d *shareRootDir) Read([]byte) (int, error)   { return 0, io.EOF }
func (d *shareRootDir) Close() error               { return nil }
func (d *shareRootDir) ReadDir(n int) ([]fs.DirEntry, error) {
	if d.done {
		if n <= 0 {
			return nil, nil
		}
		return nil, io.EOF
	}
	d.done = true
	return []fs.DirEntry{syntheticDirEntry{"fonts"}}, nil
}

type hostFontDir struct {
	dir     string
	entries []fs.DirEntry
	pos     int
}

func (d *hostFontDir) Stat() (fs.FileInfo, error) { return os.Stat(d.dir) }
func (d *hostFontDir) Read([]byte) (int, error)   { return 0, io.EOF }
func (d *hostFontDir) Close() error               { return nil }
func (d *hostFontDir) ReadDir(n int) ([]fs.DirEntry, error) {
	if d.entries == nil {
		all, err := os.ReadDir(d.dir)
		if err != nil {
			return nil, err
		}
		d.entries = make([]fs.DirEntry, 0, len(all))
		for _, e := range all {
			if !e.IsDir() {
				d.entries = append(d.entries, e)
			}
		}
	}
	if d.pos >= len(d.entries) {
		if n <= 0 {
			return nil, nil
		}
		return nil, io.EOF
	}
	if n <= 0 || d.pos+n > len(d.entries) {
		res := d.entries[d.pos:]
		d.pos = len(d.entries)
		return res, nil
	}
	res := d.entries[d.pos : d.pos+n]
	d.pos += n
	return res, nil
}

func resolveWindowsFontsDir() string {
	candidates := make([]string, 0, 2)
	if winDir := strings.TrimSpace(os.Getenv("WINDIR")); winDir != "" {
		candidates = append(candidates, filepath.Join(winDir, "Fonts"))
	}
	candidates = append(candidates, `C:\Windows\Fonts`)
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && info.IsDir() {
			return c
		}
	}
	return ""
}

func (r *Renderer) buildFSConfig() wazero.FSConfig {
	fsCfg := wazero.NewFSConfig()
	if r.cfg.FontsFS != nil {
		return fsCfg.WithFSMount(&shareFontsFS{fsys: r.cfg.FontsFS}, "/usr/share")
	}
	if !r.cfg.DisableSystemFonts && runtime.GOOS == "windows" {
		if fontsDir := resolveWindowsFontsDir(); fontsDir != "" {
			return fsCfg.WithFSMount(&shareFontsFS{hostDir: fontsDir}, "/usr/share")
		}
	}
	return fsCfg
}

func (r *Renderer) acquire(ctx context.Context) (pdfium.Pdfium, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil, nil, errors.New("PDF 렌더러가 이미 종료되었습니다")
	}
	if r.idleTimer != nil {
		r.idleTimer.Stop()
		r.idleTimer = nil
	}
	if r.pool == nil {
		pool, err := webassembly.Init(webassembly.Config{
			MinIdle:      0,
			MaxIdle:      r.cfg.MaxWorkers,
			MaxTotal:     r.cfg.MaxWorkers,
			FSConfig:     r.buildFSConfig(),
			Stdout:       io.Discard,
			Stderr:       safeStderrWriter(os.Stderr),
			ReuseWorkers: true,
		})
		if err != nil {
			r.mu.Unlock()
			return nil, nil, fmt.Errorf("PDFium WASM 초기화 실패: %w", err)
		}
		r.pool = pool
	}
	pool := r.pool
	r.active++
	r.mu.Unlock()

	inst, err := pool.GetInstanceWithContext(ctx)
	if err != nil {
		r.releaseActive()
		return nil, nil, fmt.Errorf("PDFium 인스턴스 획득 실패: %w", err)
	}

	released := false
	release := func() {
		if released {
			return
		}
		released = true
		_ = inst.Close()
		r.releaseActive()
	}
	return inst, release, nil
}

func (r *Renderer) releaseActive() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active > 0 {
		r.active--
	}
	if r.active == 0 && !r.closed && r.pool != nil && r.cfg.IdleTimeout > 0 {
		if r.idleTimer != nil {
			r.idleTimer.Stop()
		}
		targetPool := r.pool
		r.idleTimer = time.AfterFunc(r.cfg.IdleTimeout, func() {
			r.mu.Lock()
			if r.closed || r.active > 0 || r.pool != targetPool {
				r.mu.Unlock()
				return
			}
			r.pool = nil
			r.idleTimer = nil
			r.mu.Unlock()
			if err := targetPool.Close(); err != nil {
				slog.Warn("failed to close idle PDFium WASM pool", "error", err)
			}
		})
	}
}

// PDFToImages rasterizes selected PDF pages into PNG or JPG files using embedded PDFium WASM.
func PDFToImages(inputPath, pagesExpr, format string, dpi int, outputDir, password string) (*PDFToImagesResult, error) {
	return PDFToImagesContext(context.Background(), inputPath, pagesExpr, format, dpi, outputDir, false, password)
}

// PDFToImagesContext rasterizes selected PDF pages into PNG or JPG files with context cancellation.
func PDFToImagesContext(
	ctx context.Context,
	inputPath, pagesExpr, format string,
	dpi int,
	outputDir string,
	overwrite bool,
	password string,
) (*PDFToImagesResult, error) {
	return defaultRenderer.PDFToImages(ctx, inputPath, pagesExpr, format, dpi, outputDir, overwrite, password)
}

// PDFToImages renders selected PDF pages into PNG or JPG files inside outputDir.
func (r *Renderer) PDFToImages(
	ctx context.Context,
	inputPath, pagesExpr, format string,
	dpi int,
	outputDir string,
	overwrite bool,
	password string,
) (*PDFToImagesResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	absPath := NormalizeAbsPath(inputPath)
	if absPath == "" {
		return nil, fmt.Errorf("입력 PDF 경로가 비어 있습니다")
	}
	stat, err := os.Stat(absPath)
	if err != nil {
		return nil, fmt.Errorf("PDF 파일을 찾을 수 없습니다 (%s): %w", inputPath, err)
	}
	if stat.IsDir() {
		return nil, fmt.Errorf("디렉터리는 PDF 파일이 아닙니다: %s", absPath)
	}

	if strings.TrimSpace(pagesExpr) == "" {
		pagesExpr = "all"
	}
	fmtLower := strings.ToLower(strings.TrimSpace(format))
	if fmtLower == "" {
		fmtLower = "png"
	}
	if fmtLower == "jpeg" {
		fmtLower = "jpg"
	}
	if fmtLower != "png" && fmtLower != "jpg" {
		return nil, fmt.Errorf("지원하지 않는 이미지 형식입니다 (%s): 'png' 또는 'jpg'만 지원합니다", format)
	}
	if dpi == 0 {
		dpi = DefaultDPI
	}
	if dpi < MinDPI || dpi > MaxDPI {
		return nil, fmt.Errorf("DPI 범위는 %d~%d 사이여야 합니다 (입력: %d)", MinDPI, MaxDPI, dpi)
	}

	inst, release, err := r.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()

	f, err := os.Open(absPath)
	if err != nil {
		return nil, fmt.Errorf("PDF 파일 열기 실패 (%s): %w", absPath, err)
	}
	defer f.Close()

	var pwPtr *string
	if password != "" {
		pw := password
		pwPtr = &pw
	}

	docResp, err := inst.OpenDocument(&requests.OpenDocument{
		FileReader:     f,
		FileReaderSize: stat.Size(),
		Password:       pwPtr,
	})
	if err != nil {
		return nil, fmt.Errorf("PDFium으로 문서를 열 수 없습니다 (암호가 걸렸거나 손상된 PDF일 수 있습니다): %w", err)
	}
	defer func() {
		_, _ = inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: docResp.Document})
	}()

	countResp, err := inst.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: docResp.Document})
	if err != nil {
		return nil, fmt.Errorf("PDF 페이지 수 조회 실패: %w", err)
	}
	totalPages := countResp.PageCount
	if totalPages <= 0 {
		return nil, fmt.Errorf("PDF에 렌더링할 페이지가 없습니다")
	}

	targetPages, _, err := ParsePageSelection(pagesExpr, totalPages)
	if err != nil {
		return nil, err
	}

	for _, pageNum := range targetPages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		sizeResp, err := inst.FPDF_GetPageSizeByIndex(&requests.FPDF_GetPageSizeByIndex{
			Document: docResp.Document,
			Index:    pageNum - 1,
		})
		if err != nil {
			return nil, fmt.Errorf("%d페이지 크기 조회 실패: %w", pageNum, err)
		}
		wPx := math.Ceil(sizeResp.Width / 72.0 * float64(dpi))
		hPx := math.Ceil(sizeResp.Height / 72.0 * float64(dpi))
		if wPx*hPx > float64(MaxRenderPixels) {
			recDPI := 0
			if sizeResp.Width > 0 && sizeResp.Height > 0 {
				recDPI = int(math.Floor(72.0 * math.Sqrt(float64(MaxRenderPixels)/(sizeResp.Width*sizeResp.Height))))
				if recDPI > MaxDPI {
					recDPI = MaxDPI
				}
			}
			if recDPI < MinDPI {
				return nil, fmt.Errorf("%d페이지 렌더링 크기가 너무 큽니다 (%.0f×%.0f px, 최대 %d px): 페이지 크기가 최소 DPI(%d)에서도 허용 상한을 초과합니다", pageNum, wPx, hPx, MaxRenderPixels, MinDPI)
			}
			return nil, fmt.Errorf("%d페이지 렌더링 크기가 너무 큽니다 (%.0f×%.0f px, 최대 %d px): DPI를 낮추세요 (권장 최대 DPI: %d)", pageNum, wPx, hPx, MaxRenderPixels, recDPI)
		}
	}

	outDir, err := ResolveOutputDir(absPath, outputDir, "_pages")
	if err != nil {
		return nil, err
	}

	stem := FileStem(absPath)
	outPaths := make([]string, 0, len(targetPages))
	cleanupWritten := func() {
		for _, p := range outPaths {
			_ = os.Remove(p)
		}
	}

	for _, pageNum := range targetPages {
		if err := ctx.Err(); err != nil {
			cleanupWritten()
			return nil, err
		}

		pageRender, err := inst.RenderPageInDPI(&requests.RenderPageInDPI{
			DPI:         dpi,
			RenderFlags: enums.FPDF_RENDER_FLAG_ANNOT,
			Page: requests.Page{
				ByIndex: &requests.PageByIndex{
					Document: docResp.Document,
					Index:    pageNum - 1,
				},
			},
		})
		if err != nil {
			cleanupWritten()
			return nil, fmt.Errorf("%d페이지 렌더링 실패: %w", pageNum, err)
		}

		img := pageRender.Result.RenderedImage
		if img == nil {
			img = pageRender.Result.Image
		}

		targetPath := NormalizeAbsPath(filepath.Join(outDir, fmt.Sprintf("%s_p%03d.%s", stem, pageNum, fmtLower)))
		if !overwrite {
			targetPath = UniqueFilePath(targetPath)
		}
		saveErr := saveImageFileAtomic(targetPath, img, fmtLower)
		pageRender.Cleanup()
		if saveErr != nil {
			cleanupWritten()
			return nil, saveErr
		}
		outPaths = append(outPaths, targetPath)
	}

	return &PDFToImagesResult{
		OutputDir:  outDir,
		ImagePaths: outPaths,
		Count:      len(outPaths),
	}, nil
}

func saveImageFileAtomic(targetPath string, img image.Image, format string) error {
	if img == nil {
		return fmt.Errorf("렌더링된 이미지가 비어 있습니다")
	}
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	tmpFile, err := os.CreateTemp(dir, fmt.Sprintf(".pdftools_img_%d_*.tmp", os.Getpid()))
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	var encodeErr error
	if format == "jpg" {
		encodeErr = jpeg.Encode(tmpFile, img, &jpeg.Options{Quality: 92})
	} else {
		encodeErr = png.Encode(tmpFile, img)
	}
	closeErr := tmpFile.Close()
	if encodeErr != nil {
		return encodeErr
	}
	if closeErr != nil {
		return closeErr
	}

	if err := ReplaceFile(tmpPath, targetPath); err != nil {
		return err
	}
	cleanupTmp = false
	return nil
}
