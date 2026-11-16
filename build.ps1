param(
    [switch]$SkipTests,
    [switch]$SkipInstaller
)

$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent $MyInvocation.MyCommand.Path
Push-Location $Root

try {
    Write-Host "=== 1. dist/lib/pdfium.dll 확인 ===" -ForegroundColor Cyan
    $dllPath = Join-Path $Root "dist\lib\pdfium.dll"
    if (-not (Test-Path $dllPath)) {
        throw "dist\lib\pdfium.dll 파일이 없습니다. bblanchon/pdfium-binaries (win-x64)에서 bin/pdfium.dll을 받아 배치하세요."
    }

    Write-Host "=== 1.5. assets/*.png 아이콘 리소스 확인 및 생성 ===" -ForegroundColor Cyan
    $sysoPath = Join-Path $Root "cmd\pdftools\pdftools-res.syso"
    $icoPath = Join-Path $Root "installer\appicon.ico"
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
        Write-Host "아이콘 적용: assets\$($selectedPng.Name) -> PdfTools.exe & 설치 파일" -ForegroundColor Green
        go run .\cmd\genicon -png $selectedPng.FullName -ico $icoPath -syso $sysoPath
        if ($LASTEXITCODE -ne 0) {
            throw "아이콘 리소스 생성 실패"
        }
    } else {
        Remove-Item $sysoPath -Force -ErrorAction SilentlyContinue
        Remove-Item $icoPath -Force -ErrorAction SilentlyContinue
        Write-Host "[안내] assets 폴더에 .png 파일이 없어 기본 아이콘으로 빌드합니다." -ForegroundColor Yellow
    }

    if (-not $SkipTests) {
        Write-Host "=== 2. 전체 단위 테스트 실행 ===" -ForegroundColor Cyan
        go test -v ./...
        if ($LASTEXITCODE -ne 0) {
            throw "go test 실패 (exit code: $LASTEXITCODE)"
        }
    }

    Write-Host "=== 3. PdfTools-mcp.exe 빌드 (stdio / http) ===" -ForegroundColor Cyan
    go build -ldflags "-w -s" -o "dist\PdfTools-mcp.exe" .\cmd\pdftools-mcp
    if ($LASTEXITCODE -ne 0) {
        throw "PdfTools-mcp.exe 빌드 실패"
    }

    Write-Host "=== 4. PdfTools.exe 빌드 (Wails v2 GUI) ===" -ForegroundColor Cyan
    go build -tags desktop,production -ldflags "-w -s -H windowsgui" -o "dist\PdfTools.exe" .\cmd\pdftools
    if ($LASTEXITCODE -ne 0) {
        throw "PdfTools.exe 빌드 실패"
    }

    Write-Host "=== 5. dist 배포 구성물 확인 ===" -ForegroundColor Cyan
    Get-Item "dist\PdfTools.exe", "dist\PdfTools-mcp.exe", "dist\lib\pdfium.dll" |
        Select-Object Name, @{Name="SizeMB";Expression={[math]::Round($_.Length / 1MB, 2)}}, LastWriteTime |
        Format-Table -AutoSize

    if (-not $SkipInstaller) {
        $iscc = $null
        $cmd = Get-Command "iscc.exe" -ErrorAction SilentlyContinue
        if ($cmd) {
            $iscc = $cmd.Source
        } else {
            $candidates = @(
                "${env:ProgramFiles}\Inno Setup 7\ISCC.exe",
                "${env:ProgramFiles(x86)}\Inno Setup 7\ISCC.exe",
                "${env:LOCALAPPDATA}\Programs\Inno Setup 7\ISCC.exe",
                "${env:ProgramFiles(x86)}\Inno Setup 6\ISCC.exe",
                "${env:ProgramFiles}\Inno Setup 6\ISCC.exe",
                "${env:LOCALAPPDATA}\Programs\Inno Setup 6\ISCC.exe"
            )
            foreach ($c in $candidates) {
                if (Test-Path $c) { $iscc = $c; break }
            }
        }

        if ($iscc) {
            Write-Host "=== 6. Inno Setup 설치 파일 컴파일 ===" -ForegroundColor Cyan
            & $iscc "installer\setup.iss"
            if ($LASTEXITCODE -ne 0) {
                throw "Inno Setup 컴파일 실패"
            }
        } else {
            Write-Host "[안내] Inno Setup (ISCC.exe)이 설치되어 있지 않아 설치 파일(.exe) 컴파일은 건너뛰었습니다." -ForegroundColor Yellow
            Write-Host "       Inno Setup 설치 후 'iscc.exe installer\setup.iss' 또는 '.\build.ps1'을 실행하면 설치 파일이 생성됩니다." -ForegroundColor Yellow
        }
    }

    Write-Host "빌드가 성공적으로 완료되었습니다." -ForegroundColor Green
} finally {
    Pop-Location
}

