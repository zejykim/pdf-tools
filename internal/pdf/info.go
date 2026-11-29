package pdf

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
)

var (
	// ErrPasswordRequired indicates an encrypted PDF was opened without a password.
	ErrPasswordRequired = errors.New("PDF 암호가 필요합니다")
	// ErrWrongPassword indicates the supplied PDF password was rejected.
	ErrWrongPassword = errors.New("PDF 암호가 올바르지 않습니다")
)

func classifyPasswordError(err error, password string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pdfcpu.ErrWrongPassword) ||
		errors.Is(err, pdfcpu.ErrEncrypted) ||
		errors.Is(err, pdfcpu.ErrOwnerPasswordRequired) {
		if password == "" {
			return fmt.Errorf("%w: %v", ErrPasswordRequired, err)
		}
		return fmt.Errorf("%w: %v", ErrWrongPassword, err)
	}
	return nil
}

// PageSizeInfo describes the dimensions and paper label of a single PDF page.
type PageSizeInfo struct {
	Page     int     `json:"page"`
	WidthPt  float64 `json:"width_pt"`
	HeightPt float64 `json:"height_pt"`
	Label    string  `json:"label"`
}

// PDFInfo contains lightweight metadata extracted without rendering thumbnails.
type PDFInfo struct {
	Path          string         `json:"path"`
	FileName      string         `json:"file_name"`
	FileSizeBytes int64          `json:"file_size_bytes"`
	PageCount     int            `json:"page_count"`
	Encrypted     bool           `json:"encrypted"`
	PageSizes     []PageSizeInfo `json:"page_sizes"`
}

// GetPDFInfo reads structural PDF metadata quickly without rasterizing pages.
func GetPDFInfo(path, password string) (*PDFInfo, error) {
	return GetPDFInfoContext(context.Background(), path, password)
}

// GetPDFInfoContext reads structural PDF metadata quickly with context cancellation support.
func GetPDFInfoContext(ctx context.Context, path, password string) (*PDFInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	absPath := NormalizeAbsPath(path)
	if absPath == "" {
		return nil, fmt.Errorf("PDF 파일 경로가 비어 있습니다")
	}
	stat, err := os.Stat(absPath)
	if err != nil {
		return nil, fmt.Errorf("PDF 파일을 찾을 수 없습니다 (%s): %w", path, err)
	}
	if stat.IsDir() {
		return nil, fmt.Errorf("디렉터리는 PDF 파일이 아닙니다: %s", absPath)
	}

	f, err := os.Open(absPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	conf := newConfig(password)
	info, err := api.PDFInfo(ctx, f, filepath.Base(absPath), []string{"1-"}, false, conf)
	if err != nil {
		if pwErr := classifyPasswordError(err, password); pwErr != nil {
			return nil, fmt.Errorf("PDF 정보를 읽을 수 없습니다 (%s): %w", filepath.Base(absPath), pwErr)
		}
		return nil, fmt.Errorf("PDF 정보를 읽을 수 없습니다 (%s): %w", filepath.Base(absPath), err)
	}

	pageSizes := make([]PageSizeInfo, 0, info.PageCount)
	if len(info.PageBoundaries) > 0 {
		for idx, pb := range info.PageBoundaries {
			rect := pb.CropBox()
			if rect == nil {
				rect = pb.MediaBox()
			}
			var w, h float64
			if rect != nil {
				w = math.Round(rect.Width()*100) / 100
				h = math.Round(rect.Height()*100) / 100
				if pb.Rot == 90 || pb.Rot == 270 || pb.Rot == -90 {
					w, h = h, w
				}
			}
			pageSizes = append(pageSizes, PageSizeInfo{
				Page:     idx + 1,
				WidthPt:  w,
				HeightPt: h,
				Label:    ClassifyPaperSize(w, h),
			})
		}
	} else if len(info.Dimensions) > 0 {
		d := info.Dimensions[0]
		w := math.Round(d.Width*100) / 100
		h := math.Round(d.Height*100) / 100
		label := ClassifyPaperSize(w, h)
		for p := 1; p <= info.PageCount; p++ {
			pageSizes = append(pageSizes, PageSizeInfo{
				Page:     p,
				WidthPt:  w,
				HeightPt: h,
				Label:    label,
			})
		}
	}

	return &PDFInfo{
		Path:          absPath,
		FileName:      filepath.Base(absPath),
		FileSizeBytes: stat.Size(),
		PageCount:     info.PageCount,
		Encrypted:     info.Encrypted,
		PageSizes:     pageSizes,
	}, nil
}

// ClassifyPaperSize returns a human-readable paper format and orientation label (e.g. "A4 세로").
func ClassifyPaperSize(wPt, hPt float64) string {
	if wPt <= 0 || hPt <= 0 {
		return "알 수 없음"
	}
	orient := "세로"
	minDim, maxDim := wPt, hPt
	if wPt > hPt {
		orient = "가로"
		minDim, maxDim = hPt, wPt
	}

	type paperSpec struct {
		name   string
		shortW float64
		longH  float64
	}
	specs := []paperSpec{
		{"A3", 841.89, 1190.55},
		{"A4", 595.28, 841.89},
		{"A5", 419.53, 595.28},
		{"B5", 498.90, 708.66},
		{"Letter", 612.0, 792.0},
		{"Legal", 612.0, 1008.0},
	}

	const tol = 10.0
	for _, s := range specs {
		if math.Abs(minDim-s.shortW) <= tol && math.Abs(maxDim-s.longH) <= tol {
			return fmt.Sprintf("%s %s", s.name, orient)
		}
	}
	return fmt.Sprintf("%.0f×%.0fpt %s", wPt, hPt, orient)
}
