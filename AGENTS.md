# AGENTS.md — PDF Tools 개발자 및 AI 에이전트 유지보수 가이드

이 문서는 `PDF Tools` 저장소의 설계 맥락, 아키텍처 불변 조건, 빌드·검증 절차 및 주의사항(Gotchas)을 정리한 유지보수용 컨텍스트입니다. 사용자 안내서는 [README.md](README.md), 버전별 변경 이력은 [CHANGELOG.md](CHANGELOG.md)를 참고하세요.

---

## 1. 프로젝트 개요 및 기술 스택

**목적**: 외부 네이티브 DLL(`pdfium.dll` 등)이나 별도 런타임 없이 **단일 실행 파일(`pdf-tools.exe`)** 로 동작하는 Windows용 오프라인 경량 PDF 편집·변환 도구(GUI) + AI 에이전트 연동용 MCP 서버를 제공합니다.

- **언어 / 런타임**: Go `1.27+` (`CGO_ENABLED=0` 순수 Go 빌드)
- **데스크톱 GUI 셸**: `github.com/wailsapp/wails/v3 v3.1.0` — WebView2 기반 창(제목 `"PDF Tools"`) 및 네이티브 파일 다이얼로그·드래그 앤 드롭 지원. Node/Vite 번들러 없이 `frontend/dist` 정적 자산을 `//go:embed`로 내장.
- **PDF 구조 편집**: `github.com/pdfcpu/pdfcpu v0.16.4` — 순수 Go로 메타데이터 조회, 병합, 삭제, 추출, 회전, 순서변경, 이미지→PDF 처리.
- **PDF → 이미지 렌더링**: `github.com/klippa-app/go-pdfium v1.21.5` + `github.com/tetratelabs/wazero v1.12.0` — CGo나 외부 DLL 없이 WebAssembly 샌드박스에서 PDFium을 내장 실행.
- **MCP 서버**: `github.com/modelcontextprotocol/go-sdk v1.8.0` — 공식 Go SDK 기반 `stdio` 및 Streamable HTTP(`/mcp`) 지원.
- **Windows 리소스 생성**: `github.com/leaanthony/winicon`, `github.com/tc-hib/winres` (`cmd/genicon`에서 `.syso` 생성).

---

## 2. 구조 및 핵심 진입점

```text
pdf-tools/
├── assets/                   # appicon.png, THIRD_PARTY_LICENSES.txt
├── assets.go                 # frontend/dist, assets/appicon.png, assets/THIRD_PARTY_LICENSES.txt //go:embed
├── cmd/
│   ├── genicon/              # PNG -> cmd/pdftools/pdftools-res.syso (및 선택적 .ico) 생성
│   └── pdftools/             # 단일 진입점: GUI, --version/-v, mcp 서브커맨드 + Wails v3 /api/* 브리지
├── frontend/dist/            # 오프라인 정적 웹 UI (index.html, style.css, app.js — 번들러 미사용)
├── internal/
│   ├── pdf/                  # 순수 Go PDF 엔진 (config.go, info.go, pages.go, paths.go, ops.go, img2pdf.go, renderer.go)
│   └── mcp/                  # MCP 서버 (server.go, tools.go, http.go, run.go)
└── build.ps1                 # 아이콘 생성 -> 테스트 -> CGO_ENABLED=0 단일 dist\pdf-tools.exe 빌드
```

### 핵심 실행 흐름
1. **단일 바이너리 CLI/GUI 분기 (`cmd/pdftools/main.go`)**:
   - 시작 즉시 `slog.SetDefault`를 `os.Stderr`로 고정합니다.
   - `os.Args[1] == "--version"` 또는 `"-v"`면 `pdf-tools <Version>`을 출력하고 종료합니다.
   - `os.Args[1] == "mcp"`이면 Wails GUI 런타임을 전혀 초기화하지 않고 `mcpserver.Run`으로 진입합니다.
   - 인자 없이 실행하면 `NewDesktopApp(Version)` + `app.InitMCPFromDisk()`로 영속화된 MCP HTTP 설정(`<ConfigDir>/pdf-tools/mcp_settings.json`)을 복원한 뒤, Wails v3 `application.New`를 초기화해 `/api/*`는 `app.APIHandler()`로, 정적 파일은 `application.AssetFileServerFS(distFS)`로 라우팅합니다.
2. **프론트엔드 ↔ 백엔드 통신 (`frontend/dist/app.js` ↔ `cmd/pdftools/app.go`)**:
   - 인프로세스 HTTP 브리지(`fetch('/api/...')`)로 JSON 요청을 주고받습니다.
   - 편집 API(`/api/select-files`, `/api/inspect-pdf`, `/api/merge`, `/api/delete`, `/api/extract`, `/api/rotate`, `/api/reorder`, `/api/pdf-to-images`, `/api/images-to-pdf`, `/api/reveal`) 외에, `ⓘ` 프로그램 정보 모달용 엔드포인트(`/api/about`, `/api/appicon.png`, `/api/licenses`, `/api/mcp/status`, `/api/mcp/config`)를 제공합니다.
   - 파일 드래그 앤 드롭은 `#drop-zone`의 `data-file-drop-target` 속성, Go 측 `events.Common.WindowFilesDropped` 리스너(`win.EmitEvent("pdftools:files-dropped", items)`), 프론트엔드 동적 `import('/wails/runtime.js')`의 `Events.On`으로 로컬 절대 경로를 전달합니다.

---

## 3. 핵심 설계 원칙 및 제약사항

### 경량 UI & 오프라인 자립성
- **미리보기 없는 메타데이터 UI**: 페이지 썸네일 렌더링 없이 파일명, 페이지 수, 용지 규격, 파일 크기만 즉시 표시해 가볍게 동작합니다.
- **무번들러 오프라인 UI**: `frontend/dist`에서 외부 CDN이나 빌드 툴체인(`npm`/`vite`)을 사용하지 않으며, `//go:embed all:frontend/dist`만으로 동작해야 합니다.

### PDF 코어 및 경로 보호 (`internal/pdf`)
- **순수 Go `CGO_ENABLED=0` 유지**: `internal/pdf`와 `internal/mcp`는 Wails/GUI 패키지에 의존하지 않아야 하며 `CGO_ENABLED=0` 빌드가 항상 성공해야 합니다.
- **비파괴 출력 기본값 (`paths.go`)**: 모든 파일 생성 작업은 `output_path` 생략 시 원본 옆 접미사(`_merged`, `_deleted`, `_extracted`, `_rotated`, `_reordered`, `_pages`, `images_combined.pdf`)로 저장하며, `overwrite=false`(기본값)이면 `output_path`가 지정된 경우에도 기존 파일 충돌 시 `_1`, `_2` 순번을 붙여 보호합니다.
- **원자적 쓰기 & 임시 파일 격리**: PDF 쓰기(`WithSafeOutput`), 이미지 저장(`saveImageFileAtomic`), MCP 설정 저장(`saveSettingsLocked`)은 대상 디렉터리에 임시 파일을 작성·닫기 후 `os.Rename`으로 교체합니다. 병합·분할 임시 디렉터리도 PID가 포함된 고유 경로를 사용합니다.
- **컨텍스트 취소 & 리소스 정리**: 모든 PDF/렌더링 진입점은 `*Context(ctx, ...)` 형태로 `ctx.Err()`를 확인하고 `pdfcpu` API에 `ctx`를 전파합니다. 렌더링 도중 취소/실패 시 부분 생성된 출력 파일을 즉시 정리합니다.
- **암호화 & 비표준 PDF 호환**: `newConfig`는 `model.ValidationRelaxed`를 기본으로 사용합니다.

### MCP 서버 표준 (`internal/mcp`)
- **`stdio` `stdout` 엄격 격리**: `internal/pdf/config.go`의 `init()`에서 `pdfcpulog.DisableLoggers()` + `model.ConfigPath = "disable"`, `internal/pdf/renderer.go`의 Wazero 설정에서 `Stdout: io.Discard`를 유지해야 합니다. 모든 서버 로그는 `slog`(`os.Stderr`)로만 기록합니다.
- **전송 계층 제한**: `stdio`와 Streamable HTTP(`/mcp`, `/health`)만 제공합니다. 레거시 `/sse` 및 `/message` 엔드포인트는 두지 않습니다.
- **도구 계약 (8종)**: 모든 도구는 `<domain>_<action>` 명명(`pdf_get_info`, `pdf_merge`, `pdf_delete_pages`, `pdf_extract_pages`, `pdf_rotate_pages`, `pdf_reorder_pages`, `pdf_to_images`, `images_to_pdf`), `ToolAnnotations`, 정규화된 절대 경로 입출력, 구조화 JSON(`status`, 입출력 경로, 요약 카운트, `message`), 실패 시 `isError: true` 및 유효 범위 안내를 따릅니다.
- **컨텍스트 예산 보호 & 1:N 출력**: `pdf_get_info`는 기본 100페이지까지만 `page_sizes`를 반환(`pages_truncated: true`, 전체 조회는 `include_all_pages: true`)합니다. `pdf_to_images` 및 `pdf_extract_pages(split=true)`는 `output_dir`과 정렬된 절대 경로 배열 `output_files`를 함께 반환합니다.

---

## 4. 개발 환경 세팅 및 빌드·배포 절차

- **필수 도구**: Go `1.27+` (Windows x64 기준)
- **검증 및 빌드 명령어**:
  ```powershell
  # 정적 검사 및 전체 단위 테스트
  go vet ./...
  go test -count=1 -v ./...

  # 아이콘 리소스 생성 -> 테스트 -> CGO_ENABLED=0 단일 dist\pdf-tools.exe 빌드
  .\build.ps1
  ```
  - 테스트를 건너뛰려면 `.\build.ps1 -SkipTests`를 사용합니다.
  - PowerShell 실행 정책으로 스크립트 실행이 차단된 환경에서는 `powershell -ExecutionPolicy Bypass -File .\build.ps1`을 사용합니다.
  - 빌드 시 `-trimpath -tags production -ldflags "-w -s -H=windowsgui"`를 사용합니다.

---

## 5. 주의사항 및 알려진 한계 (Gotchas)

- **WASM 폰트 마운트 `/usr/share` 단일 마운트 우회 (`internal/pdf/renderer.go`)**: PDFium WASM은 `/usr/share/fonts`를 스캔할 때 `stat("/usr/share/fonts/..")`를 호출합니다. `/usr/share/fonts` 자체를 마운트 루트로 두면 Wazero가 상위 경로 접근을 `EPERM`으로 차단해 폰트 스캔이 중단되므로, 반드시 `shareFontsFS`로 **`/usr/share`를 단일 마운트**하고 하위 `fonts/`에 `FontsFS` 또는 Windows `%WINDIR%\Fonts`(`C:\Windows\Fonts`)를 읽기 전용으로 노출해야 합니다.
- **Windows `-H=windowsgui` 환경의 Wazero `os.Stderr` 우회 (`internal/pdf/renderer.go`)**: 콘솔 없이 실행된 `-H=windowsgui` GUI 프로세스는 `os.Stderr` 핸들이 무효해 Wazero `sysfs.NewStdioFile`이 `Stat()` 실패로 WASM 초기화를 중단시킵니다. `safeStderrWriter(os.Stderr)`로 유효하지 않을 때 `io.Discard`로 폴백하고 `writerOnly`로 감싸 `*os.File` 타입 단언을 회피하는 코드를 절대 제거하지 마세요.
- **`.gitignore`의 `/dist/` 경로 고정**: `.gitignore`에 `dist/`를 쓰면 `frontend/dist/` 소스까지 함께 무시되므로 반드시 루트 기준 `/dist/`를 유지해야 합니다.
- **Windows `-H=windowsgui` CLI 실행 시 콘솔 로그**: GUI 서브시스템 바이너리를 일반 터미널에서 `pdf-tools.exe mcp --http`처럼 직접 실행하면 `os.Stderr`가 콘솔에 출력되지 않을 수 있으나, AI 에이전트(MCP 클라이언트)가 `stdin`/`stdout`/`stderr` 파이프를 연결해 실행하는 `pdf-tools.exe mcp --stdio` 통신은 정상 동작합니다.
- **Wazero 메모리 회수**: `Renderer`는 첫 `pdf_to_images` 호출 시 지연 초기화되며, 유휴 타임아웃(`DefaultIdleTimeout = 60s`) 경과 시 WASM 풀을 자동 종료해 메모리를 반환합니다.
- **의존성 변경 시 라이선스 고지 동기화**: `go.mod` 의존성이 변경되면 모달 전문 보기에 내장되는 `assets/THIRD_PARTY_LICENSES.txt` 및 `frontend/dist/app.js`의 요약 목록(`LICENSE_SUMMARY`)을 함께 갱신해야 합니다.
- **비-Windows 환경 / 향후 과제**: 비-Windows OS에서는 시스템 폰트 자동 마운트가 적용되지 않으므로 필요 시 `RendererConfig.FontsFS`에 OFL 라이선스 Fallback 폰트를 연결할 수 있습니다.
