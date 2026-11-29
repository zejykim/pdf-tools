# PDF Tools

외부 프로그램이나 DLL 설치 없이 **단일 실행 파일(`pdf-tools.exe`)** 로 동작하는 Windows용 오프라인 **경량 PDF 편집·변환 도구**이자 AI 에이전트 연동용 **MCP(Model Context Protocol) 서버**입니다.

---

## 주요 기능

### 1. 데스크톱 GUI (`pdf-tools.exe`)
무거운 페이지 미리보기 렌더링 없이 드래그 앤 드롭 또는 파일 선택으로 메타데이터(파일명, 총 페이지 수, 용지 규격, 파일 크기, 암호화 여부)만 즉시 불러와 빠르게 편집합니다.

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
- **Windows 시스템 폰트 연동**: 글꼴이 임베드되지 않은 PDF를 이미지로 변환할 때도 Windows 시스템 폰트 폴더(`%WINDIR%\Fonts`)를 읽기 전용으로 참조해 문자를 렌더링합니다.
- **프로그램 정보(`ⓘ`) 및 내장 MCP 서버 제어**: 상단 탭 바 우측 끝 `ⓘ` 버튼을 통해 버전, 내장 Streamable HTTP MCP 서버 ON/OFF, 포트 지정(기본 `8765`), 엔드포인트 복사, 개발자 정보 및 오픈소스 라이선스 고지(`요약` / `전문 보기`)를 확인할 수 있습니다. *(설정한 MCP ON/OFF 및 포트 번호는 자동 저장됩니다.)*

### 2. 페이지 범위 표현식

페이지 선택/재정렬 입력칸에서 다음 표현식을 조합해 사용할 수 있습니다.

- `all`: 전체 페이지
- `1-3, 5`: 1~3페이지 및 5페이지
- `odd` / `even`: 홀수 / 짝수 페이지
- `last` / `first`: 마지막 / 첫 페이지
- `last-1` *(순서변경 전용)*: 마지막 페이지부터 1페이지까지 역순 배치

---

## 설치 및 실행

- **지원 환경**: Windows x64 (외부 DLL·런타임 별도 설치 불필요)
- **단독 실행**: `pdf-tools.exe` 단일 실행 파일만으로 데스크톱 GUI와 MCP 서버가 모두 동작합니다.

---

## 사용법 및 주요 옵션 (MCP 연동)

`pdf-tools.exe mcp` 서브커맨드로 AI 에이전트(Claude Desktop, Cursor, Antigravity 등)와 연결해 로컬 PDF 작업을 자동화할 수 있습니다. 모든 도구는 로컬 절대 경로를 입출력으로 사용하며, `output_path`를 생략하거나 `overwrite: false`(기본값)일 때 기존 파일을 덮어쓰지 않고 자동 순번으로 저장합니다.

### 연결 방식 1: `stdio` 모드 (권장)

`pdf-tools.exe` 경로를 지정하고 `args`에 `["mcp", "--stdio"]`를 전달합니다.

```json
{
  "mcpServers": {
    "pdftools": {
      "command": "C:\\path\\to\\pdf-tools.exe",
      "args": ["mcp", "--stdio"]
    }
  }
}
```

### 연결 방식 2: Streamable HTTP 모드 (`/mcp`)

`pdf-tools.exe` GUI 상단 우측 `ⓘ` 창의 **MCP 서버 (Streamable HTTP)** 스위치를 켜거나, CLI에서 직접 실행합니다.

```powershell
.\dist\pdf-tools.exe mcp --http --port 8765
```

- **Streamable HTTP 엔드포인트**: `http://127.0.0.1:8765/mcp`
- **헬스체크**: `http://127.0.0.1:8765/health`

| CLI 플래그 | 설명 | 기본값 |
| --- | --- | --- |
| `--stdio` | 표준 입출력(`stdio`) 기반 MCP 서버 실행 (`--http`와 동시 지정 불가) | `true` (플래그 미지정 시) |
| `--http` | Streamable HTTP 기반 MCP 서버 실행 | `false` |
| `--host` | HTTP 모드 바인딩 호스트 | `127.0.0.1` |
| `--port` | HTTP 모드 포트 번호 | `8765` |
| `--allow-remote` | 루프백(`127.0.0.1`, `localhost`, `::1`) 외 호스트 바인딩 허용 (인증 없음 — 신뢰된 네트워크 전용) | `false` |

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
| `pdf_get_info` | 총 페이지 수, 크기, 암호화 여부, 페이지별 용지 규격 조회 | `path`, `password`, `include_all_pages` |
| `pdf_merge` | 여러 PDF 합치기 (파일별 페이지 범위 선택 지원) | `input_paths`, `page_ranges`, `output_path`, `overwrite`, `password` |
| `pdf_delete_pages` | 지정한 페이지 삭제 | `input_path`, `pages`, `output_path`, `overwrite`, `password` |
| `pdf_extract_pages` | 지정한 페이지 추출 (단일 또는 페이지별 개별 저장) | `input_path`, `pages`, `split`, `output_path`, `overwrite`, `password` |
| `pdf_rotate_pages` | 페이지 회전 (`90`, `180`, `270`, `-90`) | `input_path`, `angle`, `pages`, `output_path`, `overwrite`, `password` |
| `pdf_reorder_pages` | 페이지 순서 재정렬 | `input_path`, `order`, `output_path`, `overwrite`, `password` |
| `pdf_to_images` | PDF 페이지를 PNG/JPG 이미지로 렌더링 (DPI `72`~`600`) | `input_path`, `pages`, `format`, `dpi`, `output_dir`, `overwrite`, `password` |
| `images_to_pdf` | PNG/JPG 이미지들을 하나의 PDF로 변환 (`a3`, `a4`, `original`) | `input_paths`, `page_size`, `output_path`, `overwrite` |

---

## 소스에서 빌드

직접 빌드하려면 **Go `1.27+`** 가 필요합니다.

```powershell
# 전체 단위 테스트 실행
go test -count=1 ./...

# 아이콘 리소스 생성 -> 테스트 -> 단일 실행 파일(dist\pdf-tools.exe) 빌드
.\build.ps1
```

---

## 관련 문서 및 라이선스

- **변경 이력**: [CHANGELOG.md](CHANGELOG.md)
- **개발자 및 에이전트 가이드**: [AGENTS.md](AGENTS.md)
- **프로젝트 라이선스**: **PolyForm Internal Use License 1.0.0** (Copyright © 2026 Kim Jinyoung) — 개인 및 사내 업무 목적의 내부 사용·수정은 허용되며 외부 재배포 및 외부 대상 상용 서비스 제공은 제한됩니다. 자세한 전문은 [LICENSE](LICENSE)를 참고하세요.
- **서드파티 오픈소스 고지**: 포함된 외부 라이브러리는 각 원래의 퍼미시브 라이선스(MIT, Apache-2.0, BSD, Zlib, FTL 등 — GPL/AGPL/LGPL 미포함)가 유지되며, 전체 고지 문구는 [assets/THIRD_PARTY_LICENSES.txt](assets/THIRD_PARTY_LICENSES.txt) 및 앱 내 **`ⓘ` (프로그램 정보)** 창에서 확인할 수 있습니다.
- **Developer**: *Vibe-coded by Kim Jinyoung.*
