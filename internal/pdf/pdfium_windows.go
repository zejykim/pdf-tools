//go:build windows

package pdf

import (
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

// PDFToImagesResult summarizes pdf_to_images execution.
type PDFToImagesResult struct {
	OutputDir  string   `json:"output_dir"`
	ImagePaths []string `json:"image_paths"`
	Count      int      `json:"count"`
}

type pdfiumLib struct {
	dll                *syscall.LazyDLL
	initLibrary        *syscall.LazyProc
	loadMemDocument    *syscall.LazyProc
	closeDocument      *syscall.LazyProc
	getPageCount       *syscall.LazyProc
	getPageSizeByIndex *syscall.LazyProc
	loadPage           *syscall.LazyProc
	closePage          *syscall.LazyProc
	bitmapCreate       *syscall.LazyProc
	bitmapFillRect     *syscall.LazyProc
	renderPageBitmap   *syscall.LazyProc
	bitmapGetBuffer    *syscall.LazyProc
	bitmapGetStride    *syscall.LazyProc
	bitmapDestroy      *syscall.LazyProc
}

var (
	pdfiumOnce sync.Once
	pdfiumInst *pdfiumLib
	pdfiumErr  error
	pdfiumMu   sync.Mutex
)

func resolvePDFiumDLLPath() (string, error) {
	candidates := make([]string, 0, 4)
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		candidates = append(candidates, filepath.Join(exeDir, "lib", "pdfium.dll"))
	}
	if cwd, err := os.Getwd(); err == nil {
		// Walk up up to 3 levels to locate dist/lib/pdfium.dll during go test
		dir := cwd
		for i := 0; i < 4; i++ {
			candidates = append(candidates,
				filepath.Join(dir, "lib", "pdfium.dll"),
				filepath.Join(dir, "dist", "lib", "pdfium.dll"),
			)
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}

	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, nil
		}
	}
	return "", fmt.Errorf("pdfium.dll을 찾을 수 없습니다 (확인된 경로: exe\\lib\\pdfium.dll 또는 dist\\lib\\pdfium.dll)")
}

func getPDFium() (*pdfiumLib, error) {
	pdfiumOnce.Do(func() {
		dllPath, err := resolvePDFiumDLLPath()
		if err != nil {
			pdfiumErr = err
			return
		}
		dll := syscall.NewLazyDLL(dllPath)
		if err := dll.Load(); err != nil {
			pdfiumErr = fmt.Errorf("pdfium.dll 로드 실패 (%s): %w", dllPath, err)
			return
		}
		lib := &pdfiumLib{
			dll:                dll,
			initLibrary:        dll.NewProc("FPDF_InitLibrary"),
			loadMemDocument:    dll.NewProc("FPDF_LoadMemDocument"),
			closeDocument:      dll.NewProc("FPDF_CloseDocument"),
			getPageCount:       dll.NewProc("FPDF_GetPageCount"),
			getPageSizeByIndex: dll.NewProc("FPDF_GetPageSizeByIndex"),
			loadPage:           dll.NewProc("FPDF_LoadPage"),
			closePage:          dll.NewProc("FPDF_ClosePage"),
			bitmapCreate:       dll.NewProc("FPDFBitmap_Create"),
			bitmapFillRect:     dll.NewProc("FPDFBitmap_FillRect"),
			renderPageBitmap:   dll.NewProc("FPDF_RenderPageBitmap"),
			bitmapGetBuffer:    dll.NewProc("FPDFBitmap_GetBuffer"),
			bitmapGetStride:    dll.NewProc("FPDFBitmap_GetStride"),
			bitmapDestroy:      dll.NewProc("FPDFBitmap_Destroy"),
		}
		lib.initLibrary.Call(0)
		pdfiumInst = lib
	})
	return pdfiumInst, pdfiumErr
}

// PDFToImages rasterizes selected PDF pages into PNG or JPG files using dist/lib/pdfium.dll.
func PDFToImages(inputPath, pagesExpr, format string, dpi int, outputDir, password string) (*PDFToImagesResult, error) {
	absPath, err := filepath.Abs(inputPath)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(absPath); err != nil {
		return nil, fmt.Errorf("PDF 파일을 찾을 수 없습니다 (%s): %w", inputPath, err)
	}

	if pagesExpr == "" {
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
		return nil, fmt.Errorf("지원하지 않는 이미지 형식입니다 (%s): png 또는 jpg만 지원합니다", format)
	}
	if dpi == 0 {
		dpi = 150
	}
	if dpi < 72 || dpi > 600 {
		return nil, fmt.Errorf("DPI 범위는 72~600이어야 합니다 (입력: %d)", dpi)
	}

	lib, err := getPDFium()
	if err != nil {
		return nil, err
	}

	pdfBytes, err := os.ReadFile(absPath)
	if err != nil {
		return nil, err
	}
	if len(pdfBytes) == 0 {
		return nil, fmt.Errorf("빈 PDF 파일입니다: %s", absPath)
	}

	var passBytes []byte
	var passPtr uintptr
	if password != "" {
		passBytes = append([]byte(password), 0)
		passPtr = uintptr(unsafe.Pointer(&passBytes[0]))
	}

	// PDFium rendering is serialized across threads for safety.
	pdfiumMu.Lock()
	defer pdfiumMu.Unlock()

	doc, _, _ := lib.loadMemDocument.Call(
		uintptr(unsafe.Pointer(&pdfBytes[0])),
		uintptr(len(pdfBytes)),
		passPtr,
	)
	if doc == 0 {
		runtime.KeepAlive(pdfBytes)
		runtime.KeepAlive(passBytes)
		return nil, fmt.Errorf("PDFium으로 문서를 열 수 없습니다 (암호가 걸렸거나 손상된 PDF일 수 있습니다)")
	}
	defer func() {
		lib.closeDocument.Call(doc)
		runtime.KeepAlive(pdfBytes)
		runtime.KeepAlive(passBytes)
	}()

	countRaw, _, _ := lib.getPageCount.Call(doc)
	totalPages := int(int32(countRaw))
	if totalPages <= 0 {
		return nil, fmt.Errorf("PDF에 렌더링할 페이지가 없습니다")
	}

	targetPages, _, err := ParsePageSelection(pagesExpr, totalPages)
	if err != nil {
		return nil, err
	}

	outDir, err := ResolveOutputDir(absPath, outputDir, "_pages")
	if err != nil {
		return nil, err
	}

	stem := FileStem(absPath)
	outPaths := make([]string, 0, len(targetPages))

	for _, pageNum := range targetPages {
		pageIdx := pageNum - 1
		var widthPt, heightPt float64
		ok, _, _ := lib.getPageSizeByIndex.Call(
			doc,
			uintptr(pageIdx),
			uintptr(unsafe.Pointer(&widthPt)),
			uintptr(unsafe.Pointer(&heightPt)),
		)
		if ok == 0 || widthPt <= 0 || heightPt <= 0 {
			return nil, fmt.Errorf("%d페이지 크기를 읽을 수 없습니다", pageNum)
		}

		pxW := int(math.Round(widthPt * float64(dpi) / 72.0))
		pxH := int(math.Round(heightPt * float64(dpi) / 72.0))
		if pxW < 1 {
			pxW = 1
		}
		if pxH < 1 {
			pxH = 1
		}

		page, _, _ := lib.loadPage.Call(doc, uintptr(pageIdx))
		if page == 0 {
			return nil, fmt.Errorf("%d페이지를 로드할 수 없습니다", pageNum)
		}

		bmp, _, _ := lib.bitmapCreate.Call(uintptr(pxW), uintptr(pxH), 0)
		if bmp == 0 {
			lib.closePage.Call(page)
			return nil, fmt.Errorf("%d페이지 비트맵 생성 실패 (%dx%d)", pageNum, pxW, pxH)
		}

		lib.bitmapFillRect.Call(bmp, 0, 0, uintptr(pxW), uintptr(pxH), 0xFFFFFFFF)
		// flags=0x01 (FPDF_ANNOT) renders annotations as well.
		lib.renderPageBitmap.Call(bmp, page, 0, 0, uintptr(pxW), uintptr(pxH), 0, 0x01)

		bufPtr, _, _ := lib.bitmapGetBuffer.Call(bmp)
		strideRaw, _, _ := lib.bitmapGetStride.Call(bmp)
		stride := int(int32(strideRaw))

		img := image.NewRGBA(image.Rect(0, 0, pxW, pxH))
		if bufPtr != 0 && stride >= pxW*4 {
			raw := unsafe.Slice((*byte)(unsafe.Pointer(bufPtr)), stride*pxH)
			for y := 0; y < pxH; y++ {
				srcRow := raw[y*stride : y*stride+pxW*4]
				dstRow := img.Pix[y*img.Stride : y*img.Stride+pxW*4]
				for x := 0; x < pxW; x++ {
					si := x * 4
					di := x * 4
					dstRow[di+0] = srcRow[si+2] // R
					dstRow[di+1] = srcRow[si+1] // G
					dstRow[di+2] = srcRow[si+0] // B
					dstRow[di+3] = 255          // A
				}
			}
		}

		lib.bitmapDestroy.Call(bmp)
		lib.closePage.Call(page)

		outFile := UniqueFilePath(filepath.Join(outDir, fmt.Sprintf("%s_p%03d.%s", stem, pageNum, fmtLower)))
		if err := saveImageFile(outFile, img, fmtLower); err != nil {
			return nil, err
		}
		outPaths = append(outPaths, outFile)
	}

	return &PDFToImagesResult{
		OutputDir:  outDir,
		ImagePaths: outPaths,
		Count:      len(outPaths),
	}, nil
}

func saveImageFile(path string, img image.Image, format string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	if format == "jpg" {
		return jpeg.Encode(f, img, &jpeg.Options{Quality: 92})
	}
	return png.Encode(f, img)
}

