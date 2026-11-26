param(
    [switch]$SkipTests
)

$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent $MyInvocation.MyCommand.Path
Push-Location $Root

try {
    Write-Host "=== 1. 과거 외부 라이브러리/이전 이름 바이너리 잔여물 정리 ===" -ForegroundColor Cyan
    Remove-Item (Join-Path $Root "dist\PdfTools-mcp.exe") -Force -ErrorAction SilentlyContinue
    Remove-Item (Join-Path $Root "dist\PdfTools.exe") -Force -ErrorAction SilentlyContinue
    Remove-Item (Join-Path $Root "dist\lib") -Recurse -Force -ErrorAction SilentlyContinue

    Write-Host "=== 2. assets/*.png 아이콘 리소스 확인 및 생성 ===" -ForegroundColor Cyan
    $sysoPath = Join-Path $Root "cmd\pdftools\pdftools-res.syso"
    $assetsDir = Join-Path $Root "assets"
    $selectedPng = $null
    if (Test-Path $assetsDir) {
        $preferred = @("appicon.png", "icon.png")
        foreach ($name in $preferred) {
            $cand = Join-Path $assetsDir $name
            if (Test-Path $cand) { $selectedPng = Get-Item $cand; break }
        }
        if (-not $selectedPng) {
            $selectedPng = Get-ChildItem -Path $assetsDir -Filter "*.png" -File | Sort-Object Name | Select-Object -First 1
        }
    }
    if ($selectedPng) {
        Write-Host "아이콘 적용: assets\$($selectedPng.Name) -> pdf-tools.exe" -ForegroundColor Green
        go run .\cmd\genicon -png $selectedPng.FullName -syso $sysoPath
        if ($LASTEXITCODE -ne 0) {
            throw "아이콘 리소스 생성 실패"
        }
    } else {
        Remove-Item $sysoPath -Force -ErrorAction SilentlyContinue
        Write-Host "[안내] assets 폴더에 .png 파일이 없어 기본 아이콘으로 빌드합니다." -ForegroundColor Yellow
    }

    if (-not $SkipTests) {
        Write-Host "=== 3. 전체 단위 테스트 실행 ===" -ForegroundColor Cyan
        go test -count=1 -v ./...
        if ($LASTEXITCODE -ne 0) {
            throw "go test 실패 (exit code: $LASTEXITCODE)"
        }
    }

    Write-Host "=== 4. 단일 실행 파일 pdf-tools.exe 빌드 (Wails v3 GUI + 내장 MCP + WASM PDFium) ===" -ForegroundColor Cyan
    New-Item -ItemType Directory -Force -Path (Join-Path $Root "dist") | Out-Null
    $prevCgo = $env:CGO_ENABLED
    $env:CGO_ENABLED = "0"
    try {
        go build -trimpath -tags production -ldflags "-w -s -H=windowsgui" -o "dist\pdf-tools.exe" .\cmd\pdftools
        if ($LASTEXITCODE -ne 0) {
            throw "pdf-tools.exe 빌드 실패"
        }
    } finally {
        if ($null -eq $prevCgo) {
            Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue
        } else {
            $env:CGO_ENABLED = $prevCgo
        }
    }

    Write-Host "=== 5. dist 배포 구성물 확인 ===" -ForegroundColor Cyan
    Get-Item "dist\pdf-tools.exe" |
        Select-Object Name, @{Name="SizeMB";Expression={[math]::Round($_.Length / 1MB, 2)}}, LastWriteTime |
        Format-Table -AutoSize

    Write-Host "빌드가 성공적으로 완료되었습니다." -ForegroundColor Green
} finally {
    Pop-Location
}
