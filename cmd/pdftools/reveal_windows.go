//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	modOle32                       = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx             = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize             = modOle32.NewProc("CoUninitialize")
	modShell32                     = syscall.NewLazyDLL("shell32.dll")
	procSHParseDisplayName         = modShell32.NewProc("SHParseDisplayName")
	procSHOpenFolderAndSelectItems = modShell32.NewProc("SHOpenFolderAndSelectItems")
	procILClone                    = modShell32.NewProc("ILClone")
	procILFindLastID               = modShell32.NewProc("ILFindLastID")
	procILRemoveLastID             = modShell32.NewProc("ILRemoveLastID")
	procILFree                     = modShell32.NewProc("ILFree")
	procShellExecuteW              = modShell32.NewProc("ShellExecuteW")
	modMpr                         = syscall.NewLazyDLL("mpr.dll")
	procWNetGetConnectionW         = modMpr.NewProc("WNetGetConnectionW")
)

const (
	coinitApartmentThreaded = 0x2
	coinitDisableOLE1DDE    = 0x4
	rpcEChangedMode         = uint32(0x80010106)
	swShowNormal            = 1
	winErrMoreData          = 234
)

// normalizeShellPath strips Windows extended-length prefixes (\\?\, \\?\UNC\)
// because Shell APIs like SHParseDisplayName and explorer.exe reject them.
func normalizeShellPath(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return ""
	}
	if len(trimmed) >= 8 && strings.EqualFold(trimmed[:8], `\\?\UNC\`) {
		trimmed = `\\` + trimmed[8:]
	} else {
		trimmed = strings.TrimPrefix(trimmed, `\\?\`)
	}
	return filepath.Clean(trimmed)
}

func runWithCOMSTA(fn func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := procCoInitializeEx.Call(0, uintptr(coinitApartmentThreaded|coinitDisableOLE1DDE))
	code := uint32(hr)
	if code == 0 || code == 1 {
		defer procCoUninitialize.Call()
	} else if code != rpcEChangedMode {
		return fmt.Errorf("CoInitializeEx failed: 0x%08X", code)
	}
	return fn()
}

func openFolderAndSelectFile(absPath string) error {
	return runWithCOMSTA(func() error {
		utf16Path, err := syscall.UTF16PtrFromString(absPath)
		if err != nil {
			return err
		}

		var fullPIDL uintptr
		hr, _, _ := procSHParseDisplayName.Call(
			uintptr(unsafe.Pointer(utf16Path)),
			0,
			uintptr(unsafe.Pointer(&fullPIDL)),
			0,
			0,
		)
		if int32(hr) < 0 || fullPIDL == 0 {
			return fmt.Errorf("SHParseDisplayName failed: 0x%08X", uint32(hr))
		}
		defer procILFree.Call(fullPIDL)

		folderPIDL, _, _ := procILClone.Call(fullPIDL)
		if folderPIDL != 0 {
			defer procILFree.Call(folderPIDL)
			removed, _, _ := procILRemoveLastID.Call(folderPIDL)
			childPIDL, _, _ := procILFindLastID.Call(fullPIDL)
			if uint32(removed) != 0 && childPIDL != 0 {
				children := [1]uintptr{childPIDL}
				hr2, _, _ := procSHOpenFolderAndSelectItems.Call(
					folderPIDL,
					1,
					uintptr(unsafe.Pointer(&children[0])),
					0,
				)
				if int32(hr2) >= 0 {
					return nil
				}
			}
		}

		hr3, _, _ := procSHOpenFolderAndSelectItems.Call(fullPIDL, 0, 0, 0)
		if int32(hr3) >= 0 {
			return nil
		}
		return fmt.Errorf("SHOpenFolderAndSelectItems failed: 0x%08X", uint32(hr3))
	})
}

func openDirectoryShell(dirPath string) error {
	return runWithCOMSTA(func() error {
		verb, err := syscall.UTF16PtrFromString("open")
		if err != nil {
			return err
		}
		target, err := syscall.UTF16PtrFromString(dirPath)
		if err != nil {
			return err
		}
		ret, _, callErr := procShellExecuteW.Call(
			0,
			uintptr(unsafe.Pointer(verb)),
			uintptr(unsafe.Pointer(target)),
			0,
			0,
			swShowNormal,
		)
		if ret <= 32 {
			return fmt.Errorf("ShellExecuteW failed (%d): %v", ret, callErr)
		}
		return nil
	})
}

func joinUNCRoot(remoteRoot, drivePath string) string {
	root := strings.TrimRight(strings.TrimSpace(remoteRoot), `\`)
	if root == "" {
		return ""
	}
	rel := ""
	if len(drivePath) >= 2 && drivePath[1] == ':' {
		rel = strings.TrimLeft(drivePath[2:], `\`)
	}
	if rel == "" {
		return root
	}
	return root + `\` + rel
}

func resolveMappedDriveToUNC(absPath string) (string, bool) {
	if len(absPath) < 2 || absPath[1] != ':' {
		return "", false
	}
	ch := absPath[0]
	if !((ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z')) {
		return "", false
	}

	localName := strings.ToUpper(absPath[:2])
	localPtr, err := syscall.UTF16PtrFromString(localName)
	if err != nil {
		return "", false
	}

	bufLen := uint32(260)
	buf := make([]uint16, bufLen)
	ret, _, _ := procWNetGetConnectionW.Call(
		uintptr(unsafe.Pointer(localPtr)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bufLen)),
	)
	if ret == winErrMoreData && bufLen > 0 {
		buf = make([]uint16, bufLen)
		ret, _, _ = procWNetGetConnectionW.Call(
			uintptr(unsafe.Pointer(localPtr)),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&bufLen)),
		)
	}
	if ret != 0 {
		return "", false
	}

	remoteRoot := syscall.UTF16ToString(buf)
	joined := joinUNCRoot(remoteRoot, absPath)
	if joined == "" {
		return "", false
	}
	return joined, true
}

func buildExplorerCmdLine(absPath string, isDir bool) string {
	if !isDir {
		return fmt.Sprintf(`explorer.exe /select,"%s"`, absPath)
	}
	if strings.HasSuffix(absPath, `\`) && !strings.ContainsAny(absPath, " \t") {
		return fmt.Sprintf(`explorer.exe %s`, absPath)
	}
	return fmt.Sprintf(`explorer.exe "%s"`, absPath)
}

func launchExplorerFallback(absPath string, isDir bool) error {
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: buildExplorerCmdLine(absPath, isDir),
	}
	return cmd.Start()
}

type revealDeps struct {
	selectFile       func(path string) error
	openDir          func(dir string) error
	resolveUNC       func(path string) (string, bool)
	fallbackExplorer func(path string, isDir bool) error
}

func revealWithDeps(absPath string, isDir bool, deps revealDeps) error {
	unc, hasUNC := deps.resolveUNC(absPath)
	hasDistinctUNC := hasUNC && unc != "" && unc != absPath

	if isDir {
		if err := deps.openDir(absPath); err == nil {
			return nil
		}
		if hasDistinctUNC {
			if err := deps.openDir(unc); err == nil {
				return nil
			}
			if err := deps.fallbackExplorer(unc, true); err == nil {
				return nil
			}
		}
		return deps.fallbackExplorer(absPath, true)
	}

	if err := deps.selectFile(absPath); err == nil {
		return nil
	}
	if hasDistinctUNC {
		if err := deps.selectFile(unc); err == nil {
			return nil
		}
	}
	if err := deps.openDir(filepath.Dir(absPath)); err == nil {
		return nil
	}
	if hasDistinctUNC {
		if err := deps.openDir(filepath.Dir(unc)); err == nil {
			return nil
		}
		if err := deps.fallbackExplorer(unc, false); err == nil {
			return nil
		}
	}
	return deps.fallbackExplorer(absPath, false)
}

func revealPathInOS(absPath string, isDir bool) error {
	return revealWithDeps(absPath, isDir, revealDeps{
		selectFile:       openFolderAndSelectFile,
		openDir:          openDirectoryShell,
		resolveUNC:       resolveMappedDriveToUNC,
		fallbackExplorer: launchExplorerFallback,
	})
}
