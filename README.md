# PdfTools

Windows용 오프라인 경량 PDF 유틸리티(GUI)와 AI 에이전트 연동을 위한 **MCP(Model Context Protocol) 서버**를 함께 제공하는 프로젝트입니다.  
Go, [Wails v2](https://wails.io/), [pdfcpu](https://pdfcpu.io/), 그리고 렌더링 엔진으로 [PDFium (`pdfium.dll`)](https://github.com/bblanchon/pdfium-binaries)을 사용합니다.

---

## 주요 기능

### 1. 데스크톱 GUI (`PdfTools.exe`)
무거운 PDF 뷰어 렌더링 없이 드래그 앤 드롭 또는 파일 선택으로 메타데이터(파일명, 총 페이지 수, 용지 규격, 파일 크기, 암호화 여부)만 즉시 불러와 빠르게 작업합니다.

상단 탭 전환형 UI에서 7가지 기능을 제공합니다.

| 탭 | 기능 | 주요 옵션 |
| --- | --- | --- |
| **합치기** | 여러 PDF를 순서대로 병합 | 파일 순서 변경(이름 ↑/↓ 정렬, 마우스 드래그, `▲`/`▼`), **파일별 페이지 범위 지정**(`all`, `1-3, 5` 등), 출력 파일명 지정 |
| **지우기** | 지정한 페이지 삭제 | 페이지 범위 표현식, 원본 덮어쓰기 옵션 |
| **추출** | 특정 페이지만 새 PDF로 추출 | 페이지 범위 표현식, 페이지별 개별 PDF 저장(`split`) |
| **회전** | 페이지 회전 | 각도 선택(`90°`, `180°`, `270°`), 대상 페이지 범위, 원본 덮어쓰기 |
| **순서변경** | 페이지 순서 재정렬 | 새 순서 표현식(예: `3, 1, 2, 4-last`, 역순 `last-1`), 원본 덮어쓰기 |
| **PDF→이미지** | PDF 페이지를 이미지로 변환 | 형식(`PNG`, `JPG`), 해상도(`72`, `150`, `200`, `300 DPI`), 페이지 범위 |
| **이미지→PDF** | PNG/JPG 이미지를 PDF로 묶기 | 용지 규격(`A3 맞춤`, `A4 맞춤`, `이미지 원본 크기`), 순서 변경(이름 ↑/↓ 정렬, 마우스 드래그, `▲`/`▼`) |

- **암호화된 PDF 지원**: 잠긴 PDF를 불러오면 비밀번호 입력 바가 표시되며 잠금 해제 후 작업할 수 있습니다.
- **시스템 테마 자동 적용**: Windows의 다크/라이트 모드 설정에 따라 UI 및 창 제목 표시줄 테마가 자동으로 적용됩니다.
- **내장 MCP HTTP 서버 토글**: GUI 실행 시 기본 상태는 `OFF`이며, 우측 하단 상태바(`MCP HTTP`)를 클릭해 필요할 때 `127.0.0.1:8765` HTTP MCP 서버를 켜고 끌 수 있습니다.

### 2. 페이지 범위 표현식

페이지 선택/재정렬 입력칸에서 다음 표현식을 조합해 사용할 수 있습니다.

- `all`: 전체 페이지
- `1-3, 5`: 1~3페이지 및 5페이지
- `odd` / `even`: 홀수 / 짝수 페이지
- `last`: 마지막 페이지
- `last-1` *(순서변경 전용)*: 마지막 페이지부터 1페이지까지 역순 배치

---

## MCP 서버 연동 (`PdfTools-mcp.exe`)

AI 에이전트(Claude Desktop, Cursor, Antigravity 등)와 연결해 로컬 PDF 파일 작업을 자동화할 수 있습니다. 파일 내용을 통째로 주고받지 않고 **로컬 절대 경로**를 입출력으로 사용하며, 구조화된 JSON 결과를 반환합니다.

### 연결 방식 1: `stdio` 모드 (권장)

설치 경로(기본 설치 시 `%ProgramFiles%\PdfTools\PdfTools-mcp.exe` 또는 프로젝트 내 `dist\PdfTools-mcp.exe`)를 지정합니다. 별도 인자가 없으면 기본 `stdio` 모드로 실행됩니다(`--stdio` 플래그 명시 가능).

```json
{
  "mcpServers": {
    "pdftools": {
      "command": "C:\\Program Files\\PdfTools\\PdfTools-mcp.exe"
    }
  }
}
```

> 설치 마법사(`PdfToolsSetup-1.1.1.exe`)에서 **사용자 PATH 환경 변수에 PdfTools 폴더 추가** 옵션을 선택했다면 `"command": "PdfTools-mcp.exe"`만으로도 실행할 수 있습니다.

### 연결 방식 2: HTTP / SSE 모드

`PdfTools.exe` GUI를 실행해 내장 서버를 켜거나, CLI에서 직접 HTTP 모드로 실행할 수 있습니다.

```powershell
.\dist\PdfTools-mcp.exe --http --port 8765
```

- **Streamable HTTP**: `http://127.0.0.1:8765/mcp`
- **Legacy SSE**: `http://127.0.0.1:8765/sse` (메시지 엔드포인트: `/message`)
- **헬스체크**: `http://127.0.0.1:8765/health`

```json
{
  "mcpServers": {
    "pdftools": {
      "url": "http://127.0.0.1:8765/mcp"
    }
  }
}
```

### 제공 MCP 도구 (8종)

| 도구 이름 | 설명 | 주요 파라미터 |
| --- | --- | --- |
| `get_pdf_info` | 총 페이지 수, 크기, 암호화 여부, 페이지별 용지 규격 조회 | `path`, `password` |
| `merge_pdfs` | 여러 PDF 합치기 (파일별 페이지 범위 선택 지원) | `input_paths`, `page_ranges`, `output_path`, `password` |
| `delete_pdf_pages` | 지정한 페이지 삭제 | `input_path`, `pages`, `output_path`, `overwrite`, `password` |
| `extract_pdf_pages` | 지정한 페이지 추출 (단일 또는 페이지별 개별 저장) | `input_path`, `pages`, `split`, `output_path`, `password` |
| `rotate_pdf_pages` | 페이지 회전 (`90`, `180`, `270`, `-90`) | `input_path`, `angle`, `pages`, `output_path`, `overwrite`, `password` |
| `reorder_pdf_pages` | 페이지 순서 재정렬 | `input_path`, `order`, `output_path`, `overwrite`, `password` |
| `pdf_to_images` | PDF 페이지를 PNG/JPG 이미지로 렌더링 (DPI `72`~`600`) | `input_path`, `pages`, `format`, `dpi`, `output_dir`, `password` |
| `images_to_pdf` | PNG/JPG 이미지들을 하나의 PDF로 변환 (`a3`, `a4`, `original`) | `input_paths`, `page_size`, `output_path` |

---

## 프로젝트 구조

```text
PdfTools/
├── assets/                 # 앱 아이콘 원본 PNG 배치 폴더 (appicon.png / icon.png)
├── cmd/
│   ├── genicon/            # PNG -> .ico 및 Windows 리소스(.syso) 생성기
│   ├── pdftools/           # Wails v2 GUI 엔트리포인트 및 백엔드 바인딩
│   └── pdftools-mcp/       # 독립 실행형 MCP 서버 CLI (--stdio / --http)
├── dist/                   # 빌드 산출물 및 런타임 라이브러리
│   ├── PdfTools.exe
│   ├── PdfTools-mcp.exe
│   └── lib/pdfium.dll      # PDF -> 이미지 렌더링용 PDFium Windows x64 DLL
├── frontend/dist/          # 오프라인 정적 웹 UI (index.html, app.js, style.css)
├── installer/              # Inno Setup 스크립트 (setup.iss) 및 설치 파일 출력
├── internal/
│   ├── mcp/                # MCP 서버, 도구 정의, stdio / HTTP(Streamable+SSE) 핸들러
│   └── pdf/                # 코어 PDF 엔진 (pdfcpu + PDFium FFI)
├── assets.go               # frontend/dist 임베드 설정
└── build.ps1               # 아이콘 생성, 테스트, 바이너리 빌드, 설치 파일 컴파일 스크립트
```

---

## 개발 환경 및 빌드

### 사전 요구사항

- **OS**: Windows x64
- **Go**: `go 1.27.0` 이상 (`go.mod` 기준)
- **PDFium DLL**: `dist\lib\pdfium.dll` 파일 필요 ([`bblanchon/pdfium-binaries`](https://github.com/bblanchon/pdfium-binaries) Windows x64 릴리스의 `bin/pdfium.dll`)
- **Inno Setup** *(선택)*: 설치 파일(`.exe`)까지 컴파일하려면 Inno Setup 6 또는 7 (`ISCC.exe`) 필요

### 테스트 및 전체 빌드

```powershell
# 전체 테스트 실행
go test -count=1 ./...

# 아이콘 리소스 생성 -> 테스트 -> GUI/MCP 바이너리 빌드 -> Inno Setup 설치 파일 생성
.\build.ps1
```

`build.ps1` 실행 시 지원 옵션:
- `.\build.ps1 -SkipTests`: 단위 테스트를 건너뛰고 빌드만 수행
- `.\build.ps1 -SkipInstaller`: Inno Setup 설치 파일 컴파일 생략

### 커스텀 아이콘 적용

`assets\` 폴더에 `appicon.png`(또는 `icon.png`, 없으면 첫 번째 `.png`) 파일을 두고 `.\build.ps1`을 실행하면 `cmd/genicon`이 자동으로 `cmd\pdftools\pdftools-res.syso`와 `installer\appicon.ico`를 생성하여 `PdfTools.exe` 및 `PdfToolsSetup-1.1.1.exe`에 적용합니다.

### 빌드 산출물

- GUI 실행 파일: `dist\PdfTools.exe`
- MCP 서버 실행 파일: `dist\PdfTools-mcp.exe`
- 설치 마법사: `installer\Output\PdfToolsSetup-1.1.1.exe`

---

## 변경 이력

### 1.1.1 (2026-11-17)
- **합치기** / **이미지→PDF** 다중 파일 목록에서 파일 이름순 오름차순(`이름 ↑`) / 내림차순(`이름 ↓`) 정렬 기능 추가

### 1.1.0 (2026-11-16)
- Windows 설치 마법사(`setup.iss`) 언어 설정을 한국어(`Korean.isl`)로 변경 및 설치 작업 안내 문구 한국어화
- **합치기** / **이미지→PDF** 파일 목록에서 마우스 드래그로 순서 변경 기능 추가
- GUI 실행 시 내장 MCP HTTP 서버 기본 상태를 `OFF`로 변경(상태바 클릭으로 ON/OFF 전환)
- Windows 시스템 다크/라이트 모드 설정에 따른 자동 다크 모드 적용

### 1.0.0 (2026-11-16)
- Wails v2 기반 오프라인 데스크톱 GUI(`PdfTools.exe`) 7개 탭(합치기, 지우기, 추출, 회전, 순서변경, PDF→이미지, 이미지→PDF) 및 드래그 앤 드롭 메타데이터 로딩 구현
- **합치기** 시 파일별 페이지 범위 지정 지원(GUI 및 MCP `merge_pdfs`의 `page_ranges`)
- PDF→이미지 변환 `200 DPI` 옵션 및 이미지→PDF `A3 맞춤` 용지 규격 추가
- `PdfTools-mcp.exe` (`stdio` 및 HTTP `/mcp`, `/sse`, `/message`, `/health`) 8종 MCP 도구 제공
- `assets/*.png` 커스텀 아이콘 자동 임베드(`cmd/genicon`) 및 Inno Setup 설치 파일(`PdfToolsSetup-1.0.0.exe`) 빌드 구성
