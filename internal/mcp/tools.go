package mcpserver

import (
	"context"
	"fmt"

	"github.com/jinyo/pdftools/internal/pdf"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func registerTools(s *server.MCPServer) {
	// 1. get_pdf_info
	s.AddTool(
		mcp.NewTool("get_pdf_info",
			mcp.WithDescription("PDF 파일의 총 페이지 수, 파일 크기, 암호화 여부, 페이지별 용지 규격(예: A4 세로)을 빠르게 조회합니다."),
			mcp.WithString("path", mcp.Required(), mcp.Description("PDF 파일의 로컬 절대 경로")),
			mcp.WithString("password", mcp.Description("암호가 걸린 PDF인 경우 비밀번호 (선택)")),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			path, err := req.RequireString("path")
			if err != nil {
				return errResult(err)
			}
			password := req.GetString("password", "")
			res, err := pdf.GetPDFInfo(path, password)
			if err != nil {
				return errResult(err)
			}
			return jsonResult(res)
		},
	)

	// 2. merge_pdfs
	s.AddTool(
		mcp.NewTool("merge_pdfs",
			mcp.WithDescription("여러 PDF 파일을 지정한 순서대로 하나의 PDF로 합칩니다. 필요 시 파일별 페이지 범위를 지정할 수 있습니다."),
			mcp.WithArray("input_paths", mcp.Required(), mcp.WithStringItems(), mcp.Description("합칠 PDF 파일들의 절대 경로 배열 (최소 2개)")),
			mcp.WithArray("page_ranges", mcp.WithStringItems(), mcp.Description("각 입력 파일별 합칠 페이지 범위 배열 (선택, 예: [\"1-3, 5\", \"all\"])")),
			mcp.WithString("output_path", mcp.Description("저장할 PDF 절대 경로 (미지정 시 첫 번째 파일 기준 *_merged.pdf 자동 생성)")),
			mcp.WithString("password", mcp.Description("공통 비밀번호 (선택)")),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			inputs, err := req.RequireStringSlice("input_paths")
			if err != nil {
				return errResult(err)
			}
			pageRanges := req.GetStringSlice("page_ranges", nil)
			if len(pageRanges) > 0 && len(pageRanges) != len(inputs) {
				return errResult(fmt.Errorf("page_ranges 길이(%d)가 input_paths 길이(%d)와 일치해야 합니다", len(pageRanges), len(inputs)))
			}
			mergeInputs := make([]pdf.MergeInput, len(inputs))
			for i, p := range inputs {
				pages := "all"
				if i < len(pageRanges) {
					pages = pageRanges[i]
				}
				mergeInputs[i] = pdf.MergeInput{Path: p, Pages: pages}
			}
			outPath := req.GetString("output_path", "")
			password := req.GetString("password", "")
			res, err := pdf.MergePDFsWithPages(mergeInputs, outPath, password)
			if err != nil {
				return errResult(err)
			}
			return jsonResult(res)
		},
	)

	// 3. delete_pdf_pages
	s.AddTool(
		mcp.NewTool("delete_pdf_pages",
			mcp.WithDescription("PDF 파일에서 지정한 페이지(예: '2, 5-7, last, odd, even')를 삭제합니다."),
			mcp.WithString("input_path", mcp.Required(), mcp.Description("원본 PDF 파일의 로컬 절대 경로")),
			mcp.WithString("pages", mcp.Required(), mcp.Description("삭제할 페이지 범위 표현식 (예: '2, 5-7, last')")),
			mcp.WithString("output_path", mcp.Description("저장할 PDF 절대 경로 (미지정 시 *_deleted.pdf 자동 생성)")),
			mcp.WithBoolean("overwrite", mcp.Description("true이면 원본 파일을 덮어씁니다 (기본값 false)")),
			mcp.WithString("password", mcp.Description("비밀번호 (선택)")),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			inPath, err := req.RequireString("input_path")
			if err != nil {
				return errResult(err)
			}
			pages, err := req.RequireString("pages")
			if err != nil {
				return errResult(err)
			}
			outPath := req.GetString("output_path", "")
			overwrite := req.GetBool("overwrite", false)
			password := req.GetString("password", "")
			res, err := pdf.DeletePages(inPath, pages, outPath, overwrite, password)
			if err != nil {
				return errResult(err)
			}
			return jsonResult(res)
		},
	)

	// 4. extract_pdf_pages
	s.AddTool(
		mcp.NewTool("extract_pdf_pages",
			mcp.WithDescription("PDF 파일에서 지정한 페이지를 추출해 새 PDF(또는 페이지별 개별 PDF)로 저장합니다."),
			mcp.WithString("input_path", mcp.Required(), mcp.Description("원본 PDF 파일의 로컬 절대 경로")),
			mcp.WithString("pages", mcp.Required(), mcp.Description("추출할 페이지 범위 표현식 (예: '1-3, 5, odd')")),
			mcp.WithBoolean("split", mcp.Description("true이면 페이지당 1개의 PDF 파일로 개별 저장합니다 (기본값 false)")),
			mcp.WithString("output_path", mcp.Description("저장할 PDF 경로 (split=true인 경우 출력 디렉터리 경로)")),
			mcp.WithString("password", mcp.Description("비밀번호 (선택)")),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			inPath, err := req.RequireString("input_path")
			if err != nil {
				return errResult(err)
			}
			pages, err := req.RequireString("pages")
			if err != nil {
				return errResult(err)
			}
			split := req.GetBool("split", false)
			outPath := req.GetString("output_path", "")
			password := req.GetString("password", "")
			res, err := pdf.ExtractPages(inPath, pages, split, outPath, password)
			if err != nil {
				return errResult(err)
			}
			return jsonResult(res)
		},
	)

	// 5. rotate_pdf_pages
	s.AddTool(
		mcp.NewTool("rotate_pdf_pages",
			mcp.WithDescription("PDF 파일의 지정한 페이지를 시계 방향(90, 180, 270, -90)으로 회전합니다."),
			mcp.WithString("input_path", mcp.Required(), mcp.Description("원본 PDF 파일의 로컬 절대 경로")),
			mcp.WithNumber("angle", mcp.Required(), mcp.Description("회전 각도 (90, 180, 270, -90 중 하나)")),
			mcp.WithString("pages", mcp.Description("회전할 페이지 범위 (기본값 'all')")),
			mcp.WithString("output_path", mcp.Description("저장할 PDF 절대 경로 (미지정 시 *_rotated.pdf 자동 생성)")),
			mcp.WithBoolean("overwrite", mcp.Description("true이면 원본 파일을 덮어씁니다 (기본값 false)")),
			mcp.WithString("password", mcp.Description("비밀번호 (선택)")),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			inPath, err := req.RequireString("input_path")
			if err != nil {
				return errResult(err)
			}
			angle, err := req.RequireInt("angle")
			if err != nil {
				return errResult(err)
			}
			pages := req.GetString("pages", "all")
			outPath := req.GetString("output_path", "")
			overwrite := req.GetBool("overwrite", false)
			password := req.GetString("password", "")
			res, err := pdf.RotatePages(inPath, angle, pages, outPath, overwrite, password)
			if err != nil {
				return errResult(err)
			}
			return jsonResult(res)
		},
	)

	// 6. reorder_pdf_pages
	s.AddTool(
		mcp.NewTool("reorder_pdf_pages",
			mcp.WithDescription("PDF 파일의 페이지 순서를 지정한 순서 표현식(예: '3, 1, 2, 4-10' 또는 'last-1')대로 재정렬합니다."),
			mcp.WithString("input_path", mcp.Required(), mcp.Description("원본 PDF 파일의 로컬 절대 경로")),
			mcp.WithString("order", mcp.Required(), mcp.Description("새 페이지 순서 (예: '3, 1, 2, 4-last' 또는 'last-1')")),
			mcp.WithString("output_path", mcp.Description("저장할 PDF 절대 경로 (미지정 시 *_reordered.pdf 자동 생성)")),
			mcp.WithBoolean("overwrite", mcp.Description("true이면 원본 파일을 덮어씁니다 (기본값 false)")),
			mcp.WithString("password", mcp.Description("비밀번호 (선택)")),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			inPath, err := req.RequireString("input_path")
			if err != nil {
				return errResult(err)
			}
			order, err := req.RequireString("order")
			if err != nil {
				return errResult(err)
			}
			outPath := req.GetString("output_path", "")
			overwrite := req.GetBool("overwrite", false)
			password := req.GetString("password", "")
			res, err := pdf.ReorderPages(inPath, order, outPath, overwrite, password)
			if err != nil {
				return errResult(err)
			}
			return jsonResult(res)
		},
	)

	// 7. pdf_to_images
	s.AddTool(
		mcp.NewTool("pdf_to_images",
			mcp.WithDescription("PDF의 지정한 페이지를 PNG 또는 JPG 이미지 파일로 변환하여 저장합니다."),
			mcp.WithString("input_path", mcp.Required(), mcp.Description("원본 PDF 파일의 로컬 절대 경로")),
			mcp.WithString("pages", mcp.Description("변환할 페이지 범위 (기본값 'all')")),
			mcp.WithString("format", mcp.Description("출력 이미지 형식 ('png' 또는 'jpg', 기본값 'png')")),
			mcp.WithNumber("dpi", mcp.Description("해상도 DPI (72~600, 기본값 150)")),
			mcp.WithString("output_dir", mcp.Description("이미지를 저장할 디렉터리 경로 (미지정 시 *_pages 폴더 자동 생성)")),
			mcp.WithString("password", mcp.Description("비밀번호 (선택)")),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			inPath, err := req.RequireString("input_path")
			if err != nil {
				return errResult(err)
			}
			pages := req.GetString("pages", "all")
			format := req.GetString("format", "png")
			dpi := req.GetInt("dpi", 150)
			outDir := req.GetString("output_dir", "")
			password := req.GetString("password", "")
			res, err := pdf.PDFToImages(inPath, pages, format, dpi, outDir, password)
			if err != nil {
				return errResult(err)
			}
			return jsonResult(res)
		},
	)

	// 8. images_to_pdf
	s.AddTool(
		mcp.NewTool("images_to_pdf",
			mcp.WithDescription("하나 이상의 PNG/JPG 이미지를 순서대로 묶어 하나의 PDF 파일로 변환합니다."),
			mcp.WithArray("input_paths", mcp.Required(), mcp.WithStringItems(), mcp.Description("변환할 이미지 파일들의 로컬 절대 경로 배열")),
			mcp.WithString("page_size", mcp.Description("용지 규격 ('a3', 'a4' 또는 'original', 기본값 'a4')")),
			mcp.WithString("output_path", mcp.Description("저장할 PDF 절대 경로 (미지정 시 images_combined.pdf 자동 생성)")),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			inputs, err := req.RequireStringSlice("input_paths")
			if err != nil {
				return errResult(err)
			}
			pageSize := req.GetString("page_size", "a4")
			outPath := req.GetString("output_path", "")
			res, err := pdf.ImagesToPDF(inputs, pageSize, outPath)
			if err != nil {
				return errResult(err)
			}
			return jsonResult(res)
		},
	)
}

