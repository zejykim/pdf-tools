package pdf

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

func newConfig(password string) *model.Configuration {
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	if password != "" {
		conf.UserPW = password
		conf.OwnerPW = password
	}
	return conf
}

// MergeResult summarizes merge_pdfs execution.
type MergeResult struct {
	OutputPath  string `json:"output_path"`
	TotalPages  int    `json:"total_pages"`
	MergedCount int    `json:"merged_count"`
}

// DeleteResult summarizes delete_pdf_pages execution.
type DeleteResult struct {
	OutputPath     string `json:"output_path"`
	DeletedPages   []int  `json:"deleted_pages"`
	RemainingPages int    `json:"remaining_pages"`
}

// ExtractResult summarizes extract_pdf_pages execution.
type ExtractResult struct {
	OutputPaths    []string `json:"output_paths"`
	ExtractedPages []int    `json:"extracted_pages"`
}

// RotateResult summarizes rotate_pdf_pages execution.
type RotateResult struct {
	OutputPath   string `json:"output_path"`
	Angle        int    `json:"angle"`
	RotatedPages []int  `json:"rotated_pages"`
}

// ReorderResult summarizes reorder_pdf_pages execution.
type ReorderResult struct {
	OutputPath string `json:"output_path"`
	PageOrder  []int  `json:"page_order"`
	TotalPages int    `json:"total_pages"`
}

// MergeInput specifies a PDF file and optional page selection/order expression (e.g. "all", "1-3, 5").
type MergeInput struct {
	Path  string `json:"path"`
	Pages string `json:"pages,omitempty"`
}

// MergePDFs combines two or more PDF files in the provided order (all pages).
func MergePDFs(inputPaths []string, outputPath, password string) (*MergeResult, error) {
	inputs := make([]MergeInput, len(inputPaths))
	for i, p := range inputPaths {
		inputs[i] = MergeInput{Path: p, Pages: "all"}
	}
	return MergePDFsWithPages(inputs, outputPath, password)
}

// MergePDFsWithPages combines two or more PDF files, optionally selecting specific pages per input file.
func MergePDFsWithPages(inputs []MergeInput, outputPath, password string) (*MergeResult, error) {
	if len(inputs) < 2 {
		return nil, fmt.Errorf("합치려면 최소 2개의 PDF 파일이 필요합니다")
	}

	tmpDir, err := os.MkdirTemp("", "pdftools_merge_*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	conf := newConfig(password)
	mergeSources := make([]string, len(inputs))
	var firstAbs string

	for i, in := range inputs {
		abs, err := filepath.Abs(in.Path)
		if err != nil {
			return nil, err
		}
		if _, err := os.Stat(abs); err != nil {
			return nil, fmt.Errorf("파일을 찾을 수 없습니다 (%s): %w", in.Path, err)
		}
		if i == 0 {
			firstAbs = abs
		}

		pagesExpr := strings.TrimSpace(in.Pages)
		if pagesExpr == "" || strings.EqualFold(pagesExpr, "all") {
			mergeSources[i] = abs
			continue
		}

		info, err := GetPDFInfo(abs, password)
		if err != nil {
			return nil, err
		}
		_, orderStrs, err := ParsePageOrder(pagesExpr, info.PageCount)
		if err != nil {
			return nil, fmt.Errorf("%s 페이지 범위 오류: %w", filepath.Base(abs), err)
		}

		tmpPart := filepath.Join(tmpDir, fmt.Sprintf("part_%03d.pdf", i))
		if err := api.CollectFile(context.Background(), abs, tmpPart, orderStrs, conf); err != nil {
			return nil, fmt.Errorf("PDF 페이지 선택 실패 (%s): %w", filepath.Base(abs), err)
		}
		mergeSources[i] = tmpPart
	}

	outPath, err := ResolveMergeOutput(firstAbs, outputPath)
	if err != nil {
		return nil, err
	}

	if err := WithSafeOutput(outPath, func(tmpOut string) error {
		return api.MergeCreateFile(context.Background(), mergeSources, tmpOut, false, conf)
	}); err != nil {
		return nil, fmt.Errorf("PDF 합치기 실패: %w", err)
	}

	info, err := GetPDFInfo(outPath, password)
	totalPages := 0
	if err == nil {
		totalPages = info.PageCount
	}

	return &MergeResult{
		OutputPath:  outPath,
		TotalPages:  totalPages,
		MergedCount: len(inputs),
	}, nil
}

// DeletePages removes specified pages from a PDF file.
func DeletePages(inputPath, pagesExpr, outputPath string, overwrite bool, password string) (*DeleteResult, error) {
	info, err := GetPDFInfo(inputPath, password)
	if err != nil {
		return nil, err
	}
	delPages, delStrs, err := ParsePageSelection(pagesExpr, info.PageCount)
	if err != nil {
		return nil, err
	}
	if len(delPages) >= info.PageCount {
		return nil, fmt.Errorf("모든 페이지(%d페이지)를 삭제할 수 없습니다", info.PageCount)
	}

	outPath, err := ResolveOutputFile(info.Path, outputPath, "_deleted", overwrite)
	if err != nil {
		return nil, err
	}

	conf := newConfig(password)
	if err := WithSafeOutput(outPath, func(tmpOut string) error {
		return api.RemovePagesFile(context.Background(), info.Path, tmpOut, delStrs, conf)
	}); err != nil {
		return nil, fmt.Errorf("페이지 삭제 실패: %w", err)
	}

	return &DeleteResult{
		OutputPath:     outPath,
		DeletedPages:   delPages,
		RemainingPages: info.PageCount - len(delPages),
	}, nil
}

// ExtractPages extracts specified pages into either one combined PDF or individual per-page PDFs.
func ExtractPages(inputPath, pagesExpr string, split bool, outputPath, password string) (*ExtractResult, error) {
	info, err := GetPDFInfo(inputPath, password)
	if err != nil {
		return nil, err
	}
	extPages, extStrs, err := ParsePageSelection(pagesExpr, info.PageCount)
	if err != nil {
		return nil, err
	}

	conf := newConfig(password)
	if !split {
		outPath, err := ResolveOutputFile(info.Path, outputPath, "_extracted", false)
		if err != nil {
			return nil, err
		}
		if err := WithSafeOutput(outPath, func(tmpOut string) error {
			return api.CollectFile(context.Background(), info.Path, tmpOut, extStrs, conf)
		}); err != nil {
			return nil, fmt.Errorf("페이지 추출 실패: %w", err)
		}
		return &ExtractResult{
			OutputPaths:    []string{outPath},
			ExtractedPages: extPages,
		}, nil
	}

	outDir, err := ResolveOutputDir(info.Path, outputPath, "_extracted")
	if err != nil {
		return nil, err
	}
	tmpDir, err := os.MkdirTemp(outDir, ".extract_tmp_*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	if err := api.ExtractPagesFile(context.Background(), info.Path, tmpDir, extStrs, conf); err != nil {
		return nil, fmt.Errorf("개별 페이지 추출 실패: %w", err)
	}

	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		return nil, err
	}
	var tmpFiles []string
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".pdf" {
			tmpFiles = append(tmpFiles, filepath.Join(tmpDir, e.Name()))
		}
	}
	sort.Strings(tmpFiles)

	stem := FileStem(info.Path)
	outPaths := make([]string, 0, len(tmpFiles))
	for i, src := range tmpFiles {
		pageNum := i + 1
		if i < len(extPages) {
			pageNum = extPages[i]
		}
		dst := UniqueFilePath(filepath.Join(outDir, fmt.Sprintf("%s_p%03d.pdf", stem, pageNum)))
		if err := os.Rename(src, dst); err != nil {
			return nil, err
		}
		outPaths = append(outPaths, dst)
	}

	return &ExtractResult{
		OutputPaths:    outPaths,
		ExtractedPages: extPages,
	}, nil
}

// RotatePages rotates selected pages (default "all") clockwise by 90, 180, or 270 degrees (or -90).
func RotatePages(inputPath string, angle int, pagesExpr, outputPath string, overwrite bool, password string) (*RotateResult, error) {
	switch angle {
	case 90, 180, 270, -90, -180, -270:
	default:
		return nil, fmt.Errorf("지원하지 않는 회전 각도입니다 (%d): 90, 180, 270, -90만 가능합니다", angle)
	}
	if pagesExpr == "" {
		pagesExpr = "all"
	}

	info, err := GetPDFInfo(inputPath, password)
	if err != nil {
		return nil, err
	}
	rotPages, rotStrs, err := ParsePageSelection(pagesExpr, info.PageCount)
	if err != nil {
		return nil, err
	}

	outPath, err := ResolveOutputFile(info.Path, outputPath, "_rotated", overwrite)
	if err != nil {
		return nil, err
	}

	conf := newConfig(password)
	if err := WithSafeOutput(outPath, func(tmpOut string) error {
		return api.RotateFile(context.Background(), info.Path, tmpOut, angle, rotStrs, conf)
	}); err != nil {
		return nil, fmt.Errorf("페이지 회전 실패: %w", err)
	}

	return &RotateResult{
		OutputPath:   outPath,
		Angle:        angle,
		RotatedPages: rotPages,
	}, nil
}

// ReorderPages builds a PDF with pages in the exact sequence given by orderExpr.
func ReorderPages(inputPath, orderExpr, outputPath string, overwrite bool, password string) (*ReorderResult, error) {
	info, err := GetPDFInfo(inputPath, password)
	if err != nil {
		return nil, err
	}
	orderPages, orderStrs, err := ParsePageOrder(orderExpr, info.PageCount)
	if err != nil {
		return nil, err
	}

	outPath, err := ResolveOutputFile(info.Path, outputPath, "_reordered", overwrite)
	if err != nil {
		return nil, err
	}

	conf := newConfig(password)
	if err := WithSafeOutput(outPath, func(tmpOut string) error {
		return api.CollectFile(context.Background(), info.Path, tmpOut, orderStrs, conf)
	}); err != nil {
		return nil, fmt.Errorf("페이지 순서 변경 실패: %w", err)
	}

	return &ReorderResult{
		OutputPath: outPath,
		PageOrder:  orderPages,
		TotalPages: len(orderPages),
	}, nil
}

