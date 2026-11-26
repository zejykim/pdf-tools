package pdf

import (
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// ImageInfo describes basic metadata of an image file without heavy decoding.
type ImageInfo struct {
	Path          string `json:"path"`
	FileName      string `json:"file_name"`
	FileSizeBytes int64  `json:"file_size_bytes"`
	Width         int    `json:"width"`
	Height        int    `json:"height"`
	Format        string `json:"format"`
}

// ImagesToPDFResult summarizes images_to_pdf execution.
type ImagesToPDFResult struct {
	OutputPath string `json:"output_path"`
	PageCount  int    `json:"page_count"`
}

// GetImageInfo reads image dimensions and format from file header.
func GetImageInfo(path string) (*ImageInfo, error) {
	absPath := NormalizeAbsPath(path)
	if absPath == "" {
		return nil, fmt.Errorf("이미지 파일 경로가 비어 있습니다")
	}
	stat, err := os.Stat(absPath)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(absPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		return nil, fmt.Errorf("이미지 형식을 읽을 수 없습니다 (%s): %w", filepath.Base(absPath), err)
	}
	return &ImageInfo{
		Path:          absPath,
		FileName:      filepath.Base(absPath),
		FileSizeBytes: stat.Size(),
		Width:         cfg.Width,
		Height:        cfg.Height,
		Format:        strings.ToUpper(format),
	}, nil
}

// ImagesToPDF converts one or more PNG/JPG images into a single PDF file.
func ImagesToPDF(inputPaths []string, pageSize, outputPath string) (*ImagesToPDFResult, error) {
	return ImagesToPDFContext(context.Background(), inputPaths, pageSize, outputPath, false)
}

// ImagesToPDFContext converts one or more PNG/JPG images into a single PDF file with context cancellation.
func ImagesToPDFContext(ctx context.Context, inputPaths []string, pageSize, outputPath string, overwrite bool) (*ImagesToPDFResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(inputPaths) == 0 {
		return nil, fmt.Errorf("변환할 이미지 파일이 최소 1개 이상 필요합니다")
	}

	absInputs := make([]string, len(inputPaths))
	for i, p := range inputPaths {
		abs := NormalizeAbsPath(p)
		if abs == "" {
			return nil, fmt.Errorf("이미지 파일 경로가 비어 있습니다 (인덱스 %d)", i)
		}
		if _, err := os.Stat(abs); err != nil {
			return nil, fmt.Errorf("이미지 파일을 찾을 수 없습니다 (%s): %w", p, err)
		}
		ext := strings.ToLower(filepath.Ext(abs))
		if ext != ".png" && ext != ".jpg" && ext != ".jpeg" {
			return nil, fmt.Errorf("지원하지 않는 이미지 형식입니다 (%s): PNG, JPG, JPEG만 지원합니다", filepath.Base(abs))
		}
		absInputs[i] = abs
	}

	outPath, err := ResolveImagesToPDFOutput(absInputs[0], outputPath, overwrite)
	if err != nil {
		return nil, err
	}

	var imp *pdfcpu.Import
	normalizedSize := strings.ToLower(strings.TrimSpace(pageSize))
	paperForms := map[string]string{
		"":   "A4",
		"a4": "A4",
		"a3": "A3",
	}
	if form, ok := paperForms[normalizedSize]; ok {
		imp, err = api.Import(fmt.Sprintf("form:%s, pos:c, sc:0.95", form), types.POINTS)
		if err != nil {
			return nil, err
		}
	} else if normalizedSize == "original" {
		imp = pdfcpu.DefaultImportConfig()
		imp.Pos = types.Full
	} else {
		return nil, fmt.Errorf("지원하지 않는 용지 크기 옵션입니다 (%s): 'a3', 'a4', 'original' 중 하나여야 합니다", pageSize)
	}

	conf := newConfig("")
	if err := WithSafeOutput(outPath, func(tmpOut string) error {
		return api.ImportImagesFile(ctx, absInputs, tmpOut, imp, conf)
	}); err != nil {
		return nil, fmt.Errorf("이미지 → PDF 변환 실패: %w", err)
	}

	return &ImagesToPDFResult{
		OutputPath: outPath,
		PageCount:  len(absInputs),
	}, nil
}
