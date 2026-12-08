package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/leaanthony/winicon"
	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

const appManifestXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly manifestVersion="1.0" xmlns="urn:schemas-microsoft-com:asm.v1" xmlns:asmv3="urn:schemas-microsoft-com:asm.v3">
    <assemblyIdentity type="win32" name="com.pdftools.app" version="2.0.2.0" processorArchitecture="*"/>
    <dependency>
        <dependentAssembly>
            <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
        </dependentAssembly>
    </dependency>
    <asmv3:application>
        <asmv3:windowsSettings>
            <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
            <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">permonitorv2,permonitor</dpiAwareness>
        </asmv3:windowsSettings>
    </asmv3:application>
</assembly>`

func generateIconAndSyso(pngPath, icoPath, sysoPath string) error {
	pngBytes, err := os.ReadFile(pngPath)
	if err != nil {
		return fmt.Errorf("PNG 파일 읽기 실패 (%s): %w", pngPath, err)
	}

	var icoBuf bytes.Buffer
	if err := winicon.GenerateIcon(bytes.NewReader(pngBytes), &icoBuf, []int{256, 128, 64, 48, 32, 16}); err != nil {
		return fmt.Errorf("ICO 변환 실패 (%s): %w", pngPath, err)
	}

	if icoPath != "" {
		if err := os.MkdirAll(filepath.Dir(icoPath), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(icoPath, icoBuf.Bytes(), 0o644); err != nil {
			return fmt.Errorf("ICO 파일 저장 실패 (%s): %w", icoPath, err)
		}
	}

	ico, err := winres.LoadICO(bytes.NewReader(icoBuf.Bytes()))
	if err != nil {
		return fmt.Errorf("ICO 리소스 로드 실패: %w", err)
	}

	rs := winres.ResourceSet{}
	// Wails v2 winc.AppIconID == 3 == winres.RT_ICON
	if err := rs.SetIcon(winres.RT_ICON, ico); err != nil {
		return fmt.Errorf("아이콘 리소스 등록 실패: %w", err)
	}

	manifest, err := winres.AppManifestFromXML([]byte(appManifestXML))
	if err != nil {
		return fmt.Errorf("매니페스트 파싱 실패: %w", err)
	}
	rs.SetManifest(manifest)

	vi := version.Info{
		FileVersion:    [4]uint16{2, 0, 2, 0},
		ProductVersion: [4]uint16{2, 0, 2, 0},
	}
	_ = vi.Set(version.LangDefault, version.ProductName, "PDF Tools")
	_ = vi.Set(version.LangDefault, version.FileDescription, "PDF Tools - Offline PDF Utility & MCP Server")
	_ = vi.Set(version.LangDefault, version.OriginalFilename, "pdf-tools.exe")
	_ = vi.Set(version.LangDefault, version.FileVersion, "2.0.2.0")
	_ = vi.Set(version.LangDefault, version.ProductVersion, "2.0.2.0")
	rs.SetVersionInfo(vi)

	if err := os.MkdirAll(filepath.Dir(sysoPath), 0o755); err != nil {
		return err
	}
	outFile, err := os.Create(sysoPath)
	if err != nil {
		return fmt.Errorf("SYSO 파일 생성 실패 (%s): %w", sysoPath, err)
	}
	defer outFile.Close()

	if err := rs.WriteObject(outFile, winres.ArchAMD64); err != nil {
		return fmt.Errorf("SYSO 쓰기 실패: %w", err)
	}
	return nil
}

func main() {
	pngPath := flag.String("png", "", "입력 PNG 파일 경로")
	icoPath := flag.String("ico", "", "출력 ICO 파일 경로")
	sysoPath := flag.String("syso", "", "출력 Windows .syso 파일 경로")
	flag.Parse()

	if *pngPath == "" || *sysoPath == "" {
		fmt.Fprintln(os.Stderr, "사용법: genicon -png <input.png> -ico <output.ico> -syso <output.syso>")
		os.Exit(1)
	}

	if err := generateIconAndSyso(*pngPath, *icoPath, *sysoPath); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
