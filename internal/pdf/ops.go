package pdf

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
)

var extractedPageSuffixRe = regexp.MustCompile(`(?i)_page_(\d+)\.pdf$`)

// MergeResult summarizes pdf_merge execution.
type MergeResult struct {
	OutputPath  string `json:"output_path"`
	TotalPages  int    `json:"total_pages"`
	MergedCount int    `json:"merged_count"`
}

// DeleteResult summarizes pdf_delete_pages execution.
type DeleteResult struct {
	OutputPath     string `json:"output_path"`
	DeletedPages   []int  `json:"deleted_pages"`
	RemainingPages int    `json:"remaining_pages"`
}

// ExtractResult summarizes pdf_extract_pages execution.
type ExtractResult struct {
	OutputDir      string   `json:"output_dir,omitempty"`
	OutputPaths    []string `json:"output_paths"`
	ExtractedPages []int    `json:"extracted_pages"`
}

// RotateResult summarizes pdf_rotate_pages execution.
type RotateResult struct {
	OutputPath   string `json:"output_path"`
	Angle        int    `json:"angle"`
	RotatedPages []int  `json:"rotated_pages"`
}

// ReorderResult summarizes pdf_reorder_pages execution.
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
	return MergePDFsWithPagesContext(context.Background(), inputs, outputPath, false, password)
}

// MergePDFsWithPages combines two or more PDF files, optionally selecting specific pages per input file.
func MergePDFsWithPages(inputs []MergeInput, outputPath, password string) (*MergeResult, error) {
	return MergePDFsWithPagesContext(context.Background(), inputs, outputPath, false, password)
}

// MergePDFsWithPagesContext combines two or more PDF files with context cancellation and non-destructive output options.
func MergePDFsWithPagesContext(ctx context.Context, inputs []MergeInput, outputPath string, overwrite bool, password string) (*MergeResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(inputs) < 2 {
		return nil, fmt.Errorf("합치려면 최소 2개의 PDF 파일이 필요합니다 (입력: %d개)", len(inputs))
	}

	tmpDir, err := os.MkdirTemp("", fmt.Sprintf("pdftools_merge_%d_*", os.Getpid()))
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	conf := newConfig(password)
	mergeSources := make([]string, len(inputs))
	var firstAbs string

	for i, in := range inputs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		abs := NormalizeAbsPath(in.Path)
		if abs == "" {
			return nil, fmt.Errorf("입력 파일 경로가 비어 있습니다 (인덱스 %d)", i)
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

		info, err := GetPDFInfoContext(ctx, abs, password)
		if err != nil {
			return nil, err
		}
		_, orderStrs, err := ParsePageOrder(pagesExpr, info.PageCount)
		if err != nil {
			return nil, fmt.Errorf("%s 페이지 범위 오류: %w", filepath.Base(abs), err)
		}

		tmpPart := filepath.Join(tmpDir, fmt.Sprintf("part_%03d.pdf", i))
		if err := api.CollectFile(ctx, abs, tmpPart, orderStrs, conf); err != nil {
			return nil, fmt.Errorf("PDF 페이지 선택 실패 (%s): %w", filepath.Base(abs), err)
		}
		mergeSources[i] = tmpPart
	}

	outPath, err := ResolveMergeOutput(firstAbs, outputPath, overwrite)
	if err != nil {
		return nil, err
	}

	if err := WithSafeOutput(outPath, func(tmpOut string) error {
		return api.MergeCreateFile(ctx, mergeSources, tmpOut, false, conf)
	}); err != nil {
		return nil, fmt.Errorf("PDF 합치기 실패: %w", err)
	}

	info, err := GetPDFInfoContext(ctx, outPath, password)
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
	return DeletePagesContext(context.Background(), inputPath, pagesExpr, outputPath, overwrite, password)
}

// DeletePagesContext removes specified pages from a PDF file with context cancellation.
func DeletePagesContext(ctx context.Context, inputPath, pagesExpr, outputPath string, overwrite bool, password string) (*DeleteResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := GetPDFInfoContext(ctx, inputPath, password)
	if err != nil {
		return nil, err
	}
	delPages, delStrs, err := ParsePageSelection(pagesExpr, info.PageCount)
	if err != nil {
		return nil, err
	}
	if len(delPages) >= info.PageCount {
		return nil, fmt.Errorf("모든 페이지(%d페이지)를 삭제할 수 없습니다 (1~%d페이지 중 일부만 지정하세요)", info.PageCount, info.PageCount)
	}

	outPath, err := ResolveOutputFile(info.Path, outputPath, "_deleted", overwrite)
	if err != nil {
		return nil, err
	}

	conf := newConfig(password)
	if err := WithSafeOutput(outPath, func(tmpOut string) error {
		return api.RemovePagesFile(ctx, info.Path, tmpOut, delStrs, conf)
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
	return ExtractPagesContext(context.Background(), inputPath, pagesExpr, split, outputPath, false, password)
}

// ExtractPagesContext extracts specified pages into one combined PDF or individual per-page PDFs with context cancellation.
func ExtractPagesContext(ctx context.Context, inputPath, pagesExpr string, split bool, outputPath string, overwrite bool, password string) (*ExtractResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := GetPDFInfoContext(ctx, inputPath, password)
	if err != nil {
		return nil, err
	}
	extPages, extStrs, err := ParsePageSelection(pagesExpr, info.PageCount)
	if err != nil {
		return nil, err
	}

	conf := newConfig(password)
	if !split {
		outPath, err := ResolveOutputFile(info.Path, outputPath, "_extracted", overwrite)
		if err != nil {
			return nil, err
		}
		if err := WithSafeOutput(outPath, func(tmpOut string) error {
			return api.CollectFile(ctx, info.Path, tmpOut, extStrs, conf)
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
	tmpDir, err := os.MkdirTemp(outDir, fmt.Sprintf(".extract_tmp_%d_*", os.Getpid()))
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	if err := api.ExtractPagesFile(ctx, info.Path, tmpDir, extStrs, conf); err != nil {
		return nil, fmt.Errorf("개별 페이지 추출 실패: %w", err)
	}

	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		return nil, err
	}
	type extractedPart struct {
		pageNum int
		path    string
	}
	var parts []extractedPart
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".pdf") {
			continue
		}
		m := extractedPageSuffixRe.FindStringSubmatch(e.Name())
		if len(m) != 2 {
			return nil, fmt.Errorf("예상하지 못한 추출 파일 이름 형식입니다: %s", e.Name())
		}
		pageNum, err := strconv.Atoi(m[1])
		if err != nil || pageNum <= 0 {
			return nil, fmt.Errorf("추출 파일에서 페이지 번호를 파싱할 수 없습니다: %s", e.Name())
		}
		parts = append(parts, extractedPart{
			pageNum: pageNum,
			path:    filepath.Join(tmpDir, e.Name()),
		})
	}
	sort.Slice(parts, func(i, j int) bool {
		return parts[i].pageNum < parts[j].pageNum
	})

	if len(parts) != len(extPages) {
		return nil, fmt.Errorf("추출된 파일 수(%d)가 선택한 페이지 수(%d)와 일치하지 않습니다", len(parts), len(extPages))
	}
	for i, part := range parts {
		if part.pageNum != extPages[i] {
			return nil, fmt.Errorf("추출된 페이지 번호(%d)가 요청한 페이지(%d)와 일치하지 않습니다", part.pageNum, extPages[i])
		}
	}

	stem := FileStem(info.Path)
	outPaths := make([]string, 0, len(parts))
	for _, part := range parts {
		if err := ctx.Err(); err != nil {
			for _, p := range outPaths {
				_ = os.Remove(p)
			}
			return nil, err
		}
		dst := NormalizeAbsPath(filepath.Join(outDir, fmt.Sprintf("%s_p%03d.pdf", stem, part.pageNum)))
		if !overwrite {
			dst = UniqueFilePath(dst)
		}
		if err := ReplaceFile(part.path, dst); err != nil {
			for _, p := range outPaths {
				_ = os.Remove(p)
			}
			return nil, err
		}
		outPaths = append(outPaths, dst)
	}

	return &ExtractResult{
		OutputDir:      outDir,
		OutputPaths:    outPaths,
		ExtractedPages: extPages,
	}, nil
}

// RotatePages rotates selected pages (default "all") clockwise by 90, 180, or 270 degrees (or -90).
func RotatePages(inputPath string, angle int, pagesExpr, outputPath string, overwrite bool, password string) (*RotateResult, error) {
	return RotatePagesContext(context.Background(), inputPath, angle, pagesExpr, outputPath, overwrite, password)
}

// RotatePagesContext rotates selected pages clockwise with context cancellation.
func RotatePagesContext(ctx context.Context, inputPath string, angle int, pagesExpr, outputPath string, overwrite bool, password string) (*RotateResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch angle {
	case 90, 180, 270, -90, -180, -270:
	default:
		return nil, fmt.Errorf("지원하지 않는 회전 각도입니다 (%d): 90, 180, 270, -90 중 하나여야 합니다", angle)
	}
	if strings.TrimSpace(pagesExpr) == "" {
		pagesExpr = "all"
	}

	info, err := GetPDFInfoContext(ctx, inputPath, password)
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
		return api.RotateFile(ctx, info.Path, tmpOut, angle, rotStrs, conf)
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
	return ReorderPagesContext(context.Background(), inputPath, orderExpr, outputPath, overwrite, password)
}

// ReorderPagesContext builds a PDF with pages in the exact sequence given by orderExpr with context cancellation.
func ReorderPagesContext(ctx context.Context, inputPath, orderExpr, outputPath string, overwrite bool, password string) (*ReorderResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := GetPDFInfoContext(ctx, inputPath, password)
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
		return api.CollectFile(ctx, info.Path, tmpOut, orderStrs, conf)
	}); err != nil {
		return nil, fmt.Errorf("페이지 순서 변경 실패: %w", err)
	}

	return &ReorderResult{
		OutputPath: outPath,
		PageOrder:  orderPages,
		TotalPages: len(orderPages),
	}, nil
}
