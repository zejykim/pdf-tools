package mcpserver

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zejykim/pdf-tools/internal/pdf"
)

const maxInspectPagesInline = 100

func boolPtr(v bool) *bool { return &v }

var (
	readOnlyAnnotations = &mcp.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: boolPtr(false),
		IdempotentHint:  true,
		OpenWorldHint:   boolPtr(false),
	}
	destructiveWriteAnnotations = &mcp.ToolAnnotations{
		ReadOnlyHint:    false,
		DestructiveHint: boolPtr(true),
		IdempotentHint:  false,
		OpenWorldHint:   boolPtr(false),
	}
)

// --- Tool Inputs ---

type PDFGetInfoInput struct {
	Path            string `json:"path" jsonschema:"PDF 파일의 로컬 절대 경로"`
	Password        string `json:"password,omitempty" jsonschema:"암호가 걸린 PDF인 경우 비밀번호 (선택)"`
	IncludeAllPages bool   `json:"include_all_pages,omitempty" jsonschema:"true이면 100페이지를 초과하는 문서도 모든 페이지 규격을 반환합니다 (기본값 false: 처음 100페이지만 포함)"`
}

type PDFMergeInput struct {
	InputPaths []string `json:"input_paths" jsonschema:"합칠 PDF 파일들의 로컬 절대 경로 배열 (최소 2개)"`
	PageRanges []string `json:"page_ranges,omitempty" jsonschema:"각 입력 파일별 합칠 페이지 범위 표현식 배열 (선택, 예: [\"1-3, 5\", \"all\"])"`
	OutputPath string   `json:"output_path,omitempty" jsonschema:"저장할 PDF 경로 (생략 시 첫 번째 입력 파일 옆 *_merged.pdf 자동 생성)"`
	Overwrite  bool     `json:"overwrite,omitempty" jsonschema:"true이면 동일 이름의 기존 출력 파일을 덮어씁니다 (기본값 false: 자동 순번으로 비파괴 저장)"`
	Password   string   `json:"password,omitempty" jsonschema:"암호가 걸린 PDF인 경우 공통 비밀번호 (선택)"`
}

type PDFDeletePagesInput struct {
	InputPath  string `json:"input_path" jsonschema:"원본 PDF 파일의 로컬 절대 경로"`
	Pages      string `json:"pages" jsonschema:"삭제할 1-based 페이지 범위 표현식 (예: '2, 5-7, last, odd, even')"`
	OutputPath string `json:"output_path,omitempty" jsonschema:"저장할 PDF 경로 (생략 시 원본 옆 *_deleted.pdf 자동 생성)"`
	Overwrite  bool   `json:"overwrite,omitempty" jsonschema:"true이면 대상 파일(output_path 미지정 시 원본)을 덮어씁니다 (기본값 false)"`
	Password   string `json:"password,omitempty" jsonschema:"비밀번호 (선택)"`
}

type PDFExtractPagesInput struct {
	InputPath  string `json:"input_path" jsonschema:"원본 PDF 파일의 로컬 절대 경로"`
	Pages      string `json:"pages" jsonschema:"추출할 1-based 페이지 범위 표현식 (예: '1-3, 5, odd')"`
	Split      bool   `json:"split,omitempty" jsonschema:"true이면 페이지당 1개의 PDF 파일로 개별 저장합니다 (기본값 false)"`
	OutputPath string `json:"output_path,omitempty" jsonschema:"저장할 PDF 경로 (split=true인 경우 출력 디렉터리 경로; 생략 시 자동 생성)"`
	Overwrite  bool   `json:"overwrite,omitempty" jsonschema:"true이면 기존 출력 파일을 덮어씁니다 (기본값 false: 자동 순번으로 비파괴 저장)"`
	Password   string `json:"password,omitempty" jsonschema:"비밀번호 (선택)"`
}

type PDFRotatePagesInput struct {
	InputPath  string `json:"input_path" jsonschema:"원본 PDF 파일의 로컬 절대 경로"`
	Angle      int    `json:"angle" jsonschema:"시계 방향 회전 각도 (90, 180, 270, -90 중 하나)"`
	Pages      string `json:"pages,omitempty" jsonschema:"회전할 1-based 페이지 범위 표현식 (기본값 'all')"`
	OutputPath string `json:"output_path,omitempty" jsonschema:"저장할 PDF 경로 (생략 시 원본 옆 *_rotated.pdf 자동 생성)"`
	Overwrite  bool   `json:"overwrite,omitempty" jsonschema:"true이면 대상 파일(output_path 미지정 시 원본)을 덮어씁니다 (기본값 false)"`
	Password   string `json:"password,omitempty" jsonschema:"비밀번호 (선택)"`
}

type PDFReorderPagesInput struct {
	InputPath  string `json:"input_path" jsonschema:"원본 PDF 파일의 로컬 절대 경로"`
	Order      string `json:"order" jsonschema:"새 1-based 페이지 순서 표현식 (예: '3, 1, 2, 4-last' 또는 'last-1')"`
	OutputPath string `json:"output_path,omitempty" jsonschema:"저장할 PDF 경로 (생략 시 원본 옆 *_reordered.pdf 자동 생성)"`
	Overwrite  bool   `json:"overwrite,omitempty" jsonschema:"true이면 대상 파일(output_path 미지정 시 원본)을 덮어씁니다 (기본값 false)"`
	Password   string `json:"password,omitempty" jsonschema:"비밀번호 (선택)"`
}

type PDFToImagesInput struct {
	InputPath string `json:"input_path" jsonschema:"원본 PDF 파일의 로컬 절대 경로"`
	Pages     string `json:"pages,omitempty" jsonschema:"변환할 1-based 페이지 범위 표현식 (기본값 'all')"`
	Format    string `json:"format,omitempty" jsonschema:"출력 이미지 형식 ('png' 또는 'jpg', 기본값 'png')"`
	DPI       int    `json:"dpi,omitempty" jsonschema:"렌더링 해상도 DPI (72~600, 기본값 150)"`
	OutputDir string `json:"output_dir,omitempty" jsonschema:"이미지를 저장할 디렉터리 경로 (생략 시 원본 옆 *_pages 폴더 자동 생성)"`
	Overwrite bool   `json:"overwrite,omitempty" jsonschema:"true이면 출력 폴더 내 동일 이름의 기존 이미지를 덮어씁니다 (기본값 false)"`
	Password  string `json:"password,omitempty" jsonschema:"비밀번호 (선택)"`
}

type ImagesToPDFInput struct {
	InputPaths []string `json:"input_paths" jsonschema:"PDF로 묶을 PNG/JPG 이미지 파일들의 로컬 절대 경로 배열 (최소 1개)"`
	PageSize   string   `json:"page_size,omitempty" jsonschema:"용지 규격 ('a3', 'a4' 또는 'original', 기본값 'a4')"`
	OutputPath string   `json:"output_path,omitempty" jsonschema:"저장할 PDF 경로 (생략 시 첫 번째 이미지 옆 images_combined.pdf 자동 생성)"`
	Overwrite  bool     `json:"overwrite,omitempty" jsonschema:"true이면 기존 출력 파일을 덮어씁니다 (기본값 false: 자동 순번으로 비파괴 저장)"`
}

// --- Tool Outputs ---

type PDFGetInfoOutput struct {
	Status         string             `json:"status"`
	InputPath      string             `json:"input_path"`
	FileName       string             `json:"file_name"`
	FileSizeBytes  int64              `json:"file_size_bytes"`
	PageCount      int                `json:"page_count"`
	Encrypted      bool               `json:"encrypted"`
	PagesTruncated bool               `json:"pages_truncated,omitempty"`
	PageSizes      []pdf.PageSizeInfo `json:"page_sizes"`
	Message        string             `json:"message"`
}

type PDFMergeOutput struct {
	Status      string   `json:"status"`
	InputPaths  []string `json:"input_paths"`
	OutputPath  string   `json:"output_path"`
	TotalPages  int      `json:"total_pages"`
	MergedCount int      `json:"merged_count"`
	Message     string   `json:"message"`
}

type PDFDeletePagesOutput struct {
	Status         string `json:"status"`
	InputPath      string `json:"input_path"`
	OutputPath     string `json:"output_path"`
	DeletedPages   []int  `json:"deleted_pages"`
	RemainingPages int    `json:"remaining_pages"`
	Message        string `json:"message"`
}

type PDFExtractPagesOutput struct {
	Status         string   `json:"status"`
	InputPath      string   `json:"input_path"`
	OutputPath     string   `json:"output_path,omitempty"`
	OutputDir      string   `json:"output_dir,omitempty"`
	OutputFiles    []string `json:"output_files"`
	ExtractedPages []int    `json:"extracted_pages"`
	Count          int      `json:"count"`
	Message        string   `json:"message"`
}

type PDFRotatePagesOutput struct {
	Status       string `json:"status"`
	InputPath    string `json:"input_path"`
	OutputPath   string `json:"output_path"`
	Angle        int    `json:"angle"`
	RotatedPages []int  `json:"rotated_pages"`
	Message      string `json:"message"`
}

type PDFReorderPagesOutput struct {
	Status     string `json:"status"`
	InputPath  string `json:"input_path"`
	OutputPath string `json:"output_path"`
	PageOrder  []int  `json:"page_order"`
	TotalPages int    `json:"total_pages"`
	Message    string `json:"message"`
}

type PDFToImagesOutput struct {
	Status      string   `json:"status"`
	InputPath   string   `json:"input_path"`
	OutputDir   string   `json:"output_dir"`
	OutputFiles []string `json:"output_files"`
	Format      string   `json:"format"`
	DPI         int      `json:"dpi"`
	Count       int      `json:"count"`
	Message     string   `json:"message"`
}

type ImagesToPDFOutput struct {
	Status     string   `json:"status"`
	InputPaths []string `json:"input_paths"`
	OutputPath string   `json:"output_path"`
	PageCount  int      `json:"page_count"`
	Message    string   `json:"message"`
}

func registerTools(srv *mcp.Server) {
	// 1. pdf_get_info
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "pdf_get_info",
		Description: "PDF 파일의 총 페이지 수, 파일 크기, 암호화 여부, 페이지별 용지 규격(예: A4 세로)을 빠르게 조회합니다. 페이지 편집 전 범위 오류를 예방하기 위해 먼저 호출하는 것을 권장합니다.",
		Annotations: readOnlyAnnotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in PDFGetInfoInput) (*mcp.CallToolResult, PDFGetInfoOutput, error) {
		info, err := pdf.GetPDFInfoContext(ctx, in.Path, in.Password)
		if err != nil {
			return nil, PDFGetInfoOutput{}, err
		}
		pageSizes := info.PageSizes
		if pageSizes == nil {
			pageSizes = []pdf.PageSizeInfo{}
		}
		truncated := false
		msg := fmt.Sprintf("PDF 분석 완료 (%s, %d페이지)", info.FileName, info.PageCount)
		if !in.IncludeAllPages && len(pageSizes) > maxInspectPagesInline {
			pageSizes = pageSizes[:maxInspectPagesInline]
			truncated = true
			msg = fmt.Sprintf("PDF 분석 완료 (%s, %d페이지 — 컨텍스트 보호를 위해 처음 %d페이지만 포함; 전체 조회는 include_all_pages=true)", info.FileName, info.PageCount, maxInspectPagesInline)
		}
		return nil, PDFGetInfoOutput{
			Status:         "success",
			InputPath:      info.Path,
			FileName:       info.FileName,
			FileSizeBytes:  info.FileSizeBytes,
			PageCount:      info.PageCount,
			Encrypted:      info.Encrypted,
			PagesTruncated: truncated,
			PageSizes:      pageSizes,
			Message:        msg,
		}, nil
	})

	// 2. pdf_merge
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "pdf_merge",
		Description: "여러 PDF 파일을 지정한 순서대로 하나의 PDF로 합칩니다. 필요 시 page_ranges로 파일별 페이지 범위를 지정할 수 있습니다. overwrite=true를 지정하면 기존 파일을 덮어씁니다 (기본값 false).",
		Annotations: destructiveWriteAnnotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in PDFMergeInput) (*mcp.CallToolResult, PDFMergeOutput, error) {
		if len(in.PageRanges) > 0 && len(in.PageRanges) != len(in.InputPaths) {
			return nil, PDFMergeOutput{}, fmt.Errorf("page_ranges 길이(%d)가 input_paths 길이(%d)와 일치해야 합니다", len(in.PageRanges), len(in.InputPaths))
		}
		mergeInputs := make([]pdf.MergeInput, len(in.InputPaths))
		absInputs := make([]string, len(in.InputPaths))
		for i, p := range in.InputPaths {
			pages := "all"
			if i < len(in.PageRanges) {
				pages = in.PageRanges[i]
			}
			abs := pdf.NormalizeAbsPath(p)
			absInputs[i] = abs
			mergeInputs[i] = pdf.MergeInput{Path: abs, Pages: pages}
		}
		res, err := pdf.MergePDFsWithPagesContext(ctx, mergeInputs, in.OutputPath, in.Overwrite, in.Password)
		if err != nil {
			return nil, PDFMergeOutput{}, err
		}
		return nil, PDFMergeOutput{
			Status:      "success",
			InputPaths:  absInputs,
			OutputPath:  res.OutputPath,
			TotalPages:  res.TotalPages,
			MergedCount: res.MergedCount,
			Message:     fmt.Sprintf("PDF 병합 완료 (%d개 파일 -> 총 %d페이지, %s)", res.MergedCount, res.TotalPages, filepath.Base(res.OutputPath)),
		}, nil
	})

	// 3. pdf_delete_pages
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "pdf_delete_pages",
		Description: "PDF 파일에서 지정한 페이지 표현식(예: '2, 5-7, last, odd, even')에 해당하는 페이지를 삭제합니다. overwrite=true를 지정하면 기존 파일을 덮어씁니다 (기본값 false).",
		Annotations: destructiveWriteAnnotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in PDFDeletePagesInput) (*mcp.CallToolResult, PDFDeletePagesOutput, error) {
		res, err := pdf.DeletePagesContext(ctx, in.InputPath, in.Pages, in.OutputPath, in.Overwrite, in.Password)
		if err != nil {
			return nil, PDFDeletePagesOutput{}, err
		}
		return nil, PDFDeletePagesOutput{
			Status:         "success",
			InputPath:      pdf.NormalizeAbsPath(in.InputPath),
			OutputPath:     res.OutputPath,
			DeletedPages:   res.DeletedPages,
			RemainingPages: res.RemainingPages,
			Message:        fmt.Sprintf("페이지 삭제 완료 (%d페이지 삭제, 남은 %d페이지 -> %s)", len(res.DeletedPages), res.RemainingPages, filepath.Base(res.OutputPath)),
		}, nil
	})

	// 4. pdf_extract_pages
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "pdf_extract_pages",
		Description: "PDF 파일에서 지정한 페이지를 추출해 새 PDF(또는 split=true일 때 페이지별 개별 PDF)로 저장합니다. overwrite=true를 지정하면 기존 파일을 덮어씁니다 (기본값 false).",
		Annotations: destructiveWriteAnnotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in PDFExtractPagesInput) (*mcp.CallToolResult, PDFExtractPagesOutput, error) {
		res, err := pdf.ExtractPagesContext(ctx, in.InputPath, in.Pages, in.Split, in.OutputPath, in.Overwrite, in.Password)
		if err != nil {
			return nil, PDFExtractPagesOutput{}, err
		}
		out := PDFExtractPagesOutput{
			Status:         "success",
			InputPath:      pdf.NormalizeAbsPath(in.InputPath),
			OutputDir:      res.OutputDir,
			OutputFiles:    res.OutputPaths,
			ExtractedPages: res.ExtractedPages,
			Count:          len(res.OutputPaths),
		}
		if !in.Split && len(res.OutputPaths) == 1 {
			out.OutputPath = res.OutputPaths[0]
			out.Message = fmt.Sprintf("페이지 추출 완료 (%d페이지 -> %s)", len(res.ExtractedPages), filepath.Base(res.OutputPaths[0]))
		} else {
			out.Message = fmt.Sprintf("개별 페이지 추출 완료 (%d개 파일 -> %s)", len(res.OutputPaths), res.OutputDir)
		}
		return nil, out, nil
	})

	// 5. pdf_rotate_pages
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "pdf_rotate_pages",
		Description: "PDF 파일의 지정한 페이지를 시계 방향(90, 180, 270, -90)으로 회전합니다. overwrite=true를 지정하면 기존 파일을 덮어씁니다 (기본값 false).",
		Annotations: destructiveWriteAnnotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in PDFRotatePagesInput) (*mcp.CallToolResult, PDFRotatePagesOutput, error) {
		pages := in.Pages
		if pages == "" {
			pages = "all"
		}
		res, err := pdf.RotatePagesContext(ctx, in.InputPath, in.Angle, pages, in.OutputPath, in.Overwrite, in.Password)
		if err != nil {
			return nil, PDFRotatePagesOutput{}, err
		}
		return nil, PDFRotatePagesOutput{
			Status:       "success",
			InputPath:    pdf.NormalizeAbsPath(in.InputPath),
			OutputPath:   res.OutputPath,
			Angle:        res.Angle,
			RotatedPages: res.RotatedPages,
			Message:      fmt.Sprintf("페이지 회전 완료 (%d°, %d페이지 -> %s)", res.Angle, len(res.RotatedPages), filepath.Base(res.OutputPath)),
		}, nil
	})

	// 6. pdf_reorder_pages
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "pdf_reorder_pages",
		Description: "PDF 파일의 페이지 순서를 지정한 순서 표현식(예: '3, 1, 2, 4-last' 또는 'last-1')대로 재정렬합니다. overwrite=true를 지정하면 기존 파일을 덮어씁니다 (기본값 false).",
		Annotations: destructiveWriteAnnotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in PDFReorderPagesInput) (*mcp.CallToolResult, PDFReorderPagesOutput, error) {
		res, err := pdf.ReorderPagesContext(ctx, in.InputPath, in.Order, in.OutputPath, in.Overwrite, in.Password)
		if err != nil {
			return nil, PDFReorderPagesOutput{}, err
		}
		return nil, PDFReorderPagesOutput{
			Status:     "success",
			InputPath:  pdf.NormalizeAbsPath(in.InputPath),
			OutputPath: res.OutputPath,
			PageOrder:  res.PageOrder,
			TotalPages: res.TotalPages,
			Message:    fmt.Sprintf("페이지 순서 변경 완료 (총 %d페이지 -> %s)", res.TotalPages, filepath.Base(res.OutputPath)),
		}, nil
	})

	// 7. pdf_to_images
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "pdf_to_images",
		Description: "PDF의 지정한 페이지를 PNG 또는 JPG 이미지 파일로 렌더링하여 출력 디렉터리에 저장합니다. overwrite=true를 지정하면 기존 파일을 덮어씁니다 (기본값 false).",
		Annotations: destructiveWriteAnnotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in PDFToImagesInput) (*mcp.CallToolResult, PDFToImagesOutput, error) {
		pages := in.Pages
		if pages == "" {
			pages = "all"
		}
		format := in.Format
		if format == "" {
			format = "png"
		}
		dpi := in.DPI
		if dpi == 0 {
			dpi = pdf.DefaultDPI
		}
		res, err := pdf.PDFToImagesContext(ctx, in.InputPath, pages, format, dpi, in.OutputDir, in.Overwrite, in.Password)
		if err != nil {
			return nil, PDFToImagesOutput{}, err
		}
		return nil, PDFToImagesOutput{
			Status:      "success",
			InputPath:   pdf.NormalizeAbsPath(in.InputPath),
			OutputDir:   res.OutputDir,
			OutputFiles: res.ImagePaths,
			Format:      format,
			DPI:         dpi,
			Count:       res.Count,
			Message:     fmt.Sprintf("PDF 이미지 변환 완료 (%d장 -> %s)", res.Count, res.OutputDir),
		}, nil
	})

	// 8. images_to_pdf
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "images_to_pdf",
		Description: "하나 이상의 PNG/JPG 이미지를 순서대로 묶어 하나의 PDF 파일로 변환합니다. overwrite=true를 지정하면 기존 파일을 덮어씁니다 (기본값 false).",
		Annotations: destructiveWriteAnnotations,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ImagesToPDFInput) (*mcp.CallToolResult, ImagesToPDFOutput, error) {
		pageSize := in.PageSize
		if pageSize == "" {
			pageSize = "a4"
		}
		absInputs := make([]string, len(in.InputPaths))
		for i, p := range in.InputPaths {
			absInputs[i] = pdf.NormalizeAbsPath(p)
		}
		res, err := pdf.ImagesToPDFContext(ctx, absInputs, pageSize, in.OutputPath, in.Overwrite)
		if err != nil {
			return nil, ImagesToPDFOutput{}, err
		}
		return nil, ImagesToPDFOutput{
			Status:     "success",
			InputPaths: absInputs,
			OutputPath: res.OutputPath,
			PageCount:  res.PageCount,
			Message:    fmt.Sprintf("이미지 → PDF 변환 완료 (%d페이지 -> %s)", res.PageCount, filepath.Base(res.OutputPath)),
		}, nil
	})
}
