# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [2.0.2] - 2026-12-08

### Fixed
- **네트워크 드라이브 및 공백 경로 폴더 열기 수정**: 네트워크 드라이브(매핑 드라이브·UNC 경로)나 공백·특수문자가 포함된 경로에서 작업 후 하단 `폴더 열기`를 누르면 "문서" 폴더가 열리던 문제를 수정해 실제 작업 폴더와 결과 파일이 정상적으로 열리도록 개선했습니다.
- **폴더 열기 실패 안내 추가**: 결과 폴더를 열지 못한 경우 무시하지 않고 하단 상태 표시줄에 오류 사유를 표시합니다.

## [2.0.1] - 2026-11-29

### Fixed
- **페이지별 분할 추출 파일명·페이지 불일치 수정**: 10페이지 이상 문서를 개별 파일(`split=true`)로 추출할 때 사전순 정렬로 인해 출력 파일명의 페이지 번호와 실제 내용이 어긋나던 문제를 수정했습니다.
- **파일 저장 시 기존 파일 보호 강화**: 파일 교체 과정에서 오류 발생 시 기존 파일(또는 `overwrite=true`로 지정된 원본 PDF)을 먼저 삭제하지 않고 보존하도록 안전성을 개선했습니다.
- **초대형 페이지 이미지 변환 보호**: `PDF → 이미지` 변환 시 렌더링 예상 픽셀 수가 허용 상한(1억 px)을 초과할 경우 메모리 고갈을 방지하기 위해 권장 최대 DPI 안내와 함께 사전 차단합니다.
- **암호화 PDF 오류 및 폴더 열기 안내 개선**: 비밀번호 미입력과 비밀번호 오류를 구분해 안내하고, 존재하지 않는 경로에 대해 폴더 열기 요청 시 오류를 반환하도록 보완했습니다.

### Changed
- **원본 덮어쓰기 확인 대화상자 추가**: GUI의 지우기·회전·순서변경 탭에서 덮어쓰기를 선택한 상태로 실행할 때 확인 모달을 표시합니다.
- **MCP HTTP 보안 및 도구 메타데이터 강화**:
  - CLI `mcp --http` 모드에서 기본 루프백 호스트 외 바인딩 시 `--allow-remote` 플래그를 필수로 요구하며, `/mcp` 엔드포인트에 교차 출처 요청 차단을 적용했습니다.
  - `overwrite` 옵션을 지원하는 모든 쓰기 MCP 도구(7종)의 `ToolAnnotations` `destructiveHint`를 `true`로 통일했습니다.

## [2.0.0] - 2026-11-26

### Changed (Breaking)
- **단일 실행 파일 통합·이름 변경 및 외부 DLL 제거**: `PdfTools.exe`와 `PdfTools-mcp.exe`를 `pdf-tools.exe` 단일 바이너리로 통합(`pdf-tools.exe mcp --stdio` / `--http`)하고, `dist/lib/pdfium.dll` 의존성을 제거하여 WebAssembly 내장 PDFium으로 독립 실행되도록 변경했습니다.
- **창 제목 및 하단 상태바 정리**: 창 제목표시줄 표기를 `"PDF Tools"`(버전 표기 제거)로 변경하고, 하단 상태바의 `MCP HTTP` 토글 버튼을 제거해 상단 우측 `ⓘ` 프로그램 정보 모달로 통합했습니다.
- **MCP 도구 이름 및 스키마 개편**:
  - `get_pdf_info` → `pdf_get_info` (`include_all_pages` 파라미터 추가, 기본 100페이지 초과 시 `page_sizes` 절단 및 `pages_truncated` 반환)
  - `merge_pdfs` → `pdf_merge` (`overwrite` 파라미터 추가)
  - `delete_pdf_pages` → `pdf_delete_pages`
  - `extract_pdf_pages` → `pdf_extract_pages` (`overwrite` 파라미터 추가, `output_dir` 및 `output_files` 절대 경로 배열 반환)
  - `rotate_pdf_pages` → `pdf_rotate_pages`
  - `reorder_pdf_pages` → `pdf_reorder_pages`
  - `pdf_to_images`: `overwrite` 파라미터 추가, `image_paths` 대신 `output_files` 절대 경로 배열 반환
  - `images_to_pdf`: `overwrite` 파라미터 추가
- **Legacy SSE 전송 제거**: HTTP MCP 서버에서 `/sse` 및 `/message` 엔드포인트를 제거하고 Streamable HTTP(`/mcp`) 및 `/health`만 제공합니다.

### Added
- **Wails v3 업그레이드**: 데스크톱 GUI 프레임워크를 Wails v3로 업그레이드하고 인프로세스 `/api/*` HTTP 브리지 및 네이티브 파일 드롭 이벤트를 적용했습니다.
- **Windows 시스템 폰트 읽기 전용 연동**: WASM PDFium 환경에서 `%WINDIR%\Fonts`(`C:\Windows\Fonts`)를 읽기 전용으로 마운트해 글꼴이 미임베드된 PDF도 `PDF → 이미지` 변환 시 정상 렌더링되도록 지원했습니다.
- **프로그램 정보(`ⓘ`) 모달 및 MCP 설정 영속화**: 상단 탭 바 우측 끝 `ⓘ` 버튼으로 버전 배지, 설명(`경량 PDF 편집·변환 도구`), MCP Streamable HTTP 서버 ON/OFF 스위치, 포트 변경·적용, 엔드포인트 복사, 설정 저장(`mcp_settings.json`), 개발자 정보 및 오픈소스 라이선스 고지(`요약` / `전문 보기`)를 제공합니다.
- **MCP 표준 메타데이터 및 안전성 강화**: 모든 MCP 도구에 `ToolAnnotations`(`readOnlyHint`, `destructiveHint`, `idempotentHint`, `openWorldHint`), 일관된 `status`·`message`·절대 경로 응답 필드, 비파괴(`overwrite: false`) 기본 충돌 회피, `context.Context` 취소 전파 및 원자적 임시 파일 저장을 적용했습니다.
- **CLI 버전 플래그**: `pdf-tools.exe --version` (`-v`) 출력을 추가했습니다.

### Removed
- **Windows 설치 마법사(`installer/`) 제거**: 단일 실행 파일(`pdf-tools.exe`) 단독 배포로 전환함에 따라 Inno Setup 설치 스크립트 및 설치 파일 빌드 단계를 제거했습니다.

## [1.1.1] - 2026-11-17

### Added
- **합치기** / **이미지→PDF** 다중 파일 목록에서 파일 이름순 오름차순(`이름 ↑`) / 내림차순(`이름 ↓`) 정렬 기능을 추가했습니다.

## [1.1.0] - 2026-11-16

### Changed
- Windows 설치 마법사 언어 설정을 한국어로 변경하고 설치 안내 문구를 한국어화했습니다.
- GUI 실행 시 내장 MCP HTTP 서버 기본 상태를 `OFF`로 변경했습니다(상태바 클릭으로 ON/OFF 전환).

### Added
- **합치기** / **이미지→PDF** 파일 목록에서 마우스 드래그로 순서 변경 기능을 추가했습니다.
- Windows 시스템 다크/라이트 모드 설정에 따른 자동 다크 모드를 적용했습니다.

## [1.0.0] - 2026-11-16

### Added
- 오프라인 데스크톱 GUI 7개 탭(합치기, 지우기, 추출, 회전, 순서변경, PDF→이미지, 이미지→PDF) 및 드래그 앤 드롭 메타데이터 로딩을 구현했습니다.
- **합치기** 시 파일별 페이지 범위 지정을 지원합니다.
- PDF→이미지 변환 `200 DPI` 옵션 및 이미지→PDF `A3 맞춤` 용지 규격을 추가했습니다.
- MCP 서버(`stdio` 및 HTTP) 8종 도구, 커스텀 아이콘 자동 임베드, Windows 설치 파일 빌드를 구성했습니다.
