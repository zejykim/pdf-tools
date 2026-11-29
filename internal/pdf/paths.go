package pdf

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// NormalizeAbsPath returns a cleaned absolute path (or empty string if blank).
func NormalizeAbsPath(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return ""
	}
	if abs, err := filepath.Abs(trimmed); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(trimmed)
}

// UniqueFilePath returns path if it does not exist, otherwise appends _1, _2, ... before the extension.
func UniqueFilePath(path string) string {
	clean := NormalizeAbsPath(path)
	if clean == "" {
		return ""
	}
	if _, err := os.Stat(clean); os.IsNotExist(err) {
		return clean
	}
	dir := filepath.Dir(clean)
	ext := filepath.Ext(clean)
	base := strings.TrimSuffix(filepath.Base(clean), ext)
	for i := 1; i < 10000; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s_%d%s", base, i, ext))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return clean
}

// UniqueDirPath returns dir if it does not exist, otherwise appends _1, _2, ...
func UniqueDirPath(dir string) string {
	clean := NormalizeAbsPath(dir)
	if clean == "" {
		return ""
	}
	if _, err := os.Stat(clean); os.IsNotExist(err) {
		return clean
	}
	parent := filepath.Dir(clean)
	base := filepath.Base(clean)
	for i := 1; i < 10000; i++ {
		candidate := filepath.Join(parent, fmt.Sprintf("%s_%d", base, i))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return clean
}

// FileStem returns the filename without its extension.
func FileStem(path string) string {
	base := filepath.Base(path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func resolveExplicitOutput(outputPath string, overwrite bool) (string, error) {
	abs := NormalizeAbsPath(outputPath)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return "", err
	}
	if !overwrite {
		return UniqueFilePath(abs), nil
	}
	return abs, nil
}

// ResolveOutputFile determines the target output PDF path while protecting existing files by default.
func ResolveOutputFile(inputPath, outputPath, suffix string, overwrite bool) (string, error) {
	if strings.TrimSpace(outputPath) != "" {
		return resolveExplicitOutput(outputPath, overwrite)
	}
	absIn := NormalizeAbsPath(inputPath)
	if overwrite {
		return absIn, nil
	}
	dir := filepath.Dir(absIn)
	stem := FileStem(absIn)
	candidate := filepath.Join(dir, stem+suffix+".pdf")
	return UniqueFilePath(candidate), nil
}

// ResolveMergeOutput determines the output path for merging multiple PDFs.
func ResolveMergeOutput(firstInputPath, outputPath string, overwrite bool) (string, error) {
	if strings.TrimSpace(outputPath) != "" {
		return resolveExplicitOutput(outputPath, overwrite)
	}
	absFirst := NormalizeAbsPath(firstInputPath)
	dir := filepath.Dir(absFirst)
	stem := FileStem(absFirst)
	return UniqueFilePath(filepath.Join(dir, stem+"_merged.pdf")), nil
}

// ResolveImagesToPDFOutput determines the output path for images-to-PDF conversion.
func ResolveImagesToPDFOutput(firstImagePath, outputPath string, overwrite bool) (string, error) {
	if strings.TrimSpace(outputPath) != "" {
		return resolveExplicitOutput(outputPath, overwrite)
	}
	absFirst := NormalizeAbsPath(firstImagePath)
	dir := filepath.Dir(absFirst)
	return UniqueFilePath(filepath.Join(dir, "images_combined.pdf")), nil
}

// ResolveOutputDir ensures a target directory exists for split PDFs or rendered images.
func ResolveOutputDir(inputPath, outputDir, defaultSuffix string) (string, error) {
	var dir string
	if strings.TrimSpace(outputDir) != "" {
		dir = NormalizeAbsPath(outputDir)
	} else {
		absIn := NormalizeAbsPath(inputPath)
		parent := filepath.Dir(absIn)
		stem := FileStem(absIn)
		dir = UniqueDirPath(filepath.Join(parent, stem+defaultSuffix))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

func isTransientRenameError(err error) bool {
	if errors.Is(err, fs.ErrPermission) {
		return true
	}
	if runtime.GOOS == "windows" {
		var errno syscall.Errno
		if errors.As(err, &errno) && (errno == 32 || errno == 33) {
			// ERROR_SHARING_VIOLATION (32) or ERROR_LOCK_VIOLATION (33)
			return true
		}
	}
	return false
}

// ReplaceFile moves tmpPath onto targetPath atomically without ever deleting targetPath first.
func ReplaceFile(tmpPath, targetPath string) error {
	const maxRetries = 5
	const retryDelay = 50 * time.Millisecond

	err := os.Rename(tmpPath, targetPath)
	for attempt := 0; err != nil && attempt < maxRetries && isTransientRenameError(err); attempt++ {
		time.Sleep(retryDelay)
		err = os.Rename(tmpPath, targetPath)
	}
	return err
}

// WithSafeOutput executes fn writing to an isolated temporary file in targetOut's directory,
// then atomically moves it to targetOut. This safely handles overwrite=true without deleting
// the destination before a successful rename.
func WithSafeOutput(targetOut string, fn func(tmpOut string) error) error {
	absTarget := NormalizeAbsPath(targetOut)
	dir := filepath.Dir(absTarget)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(dir, fmt.Sprintf(".pdftools_tmp_%d_*.pdf", os.Getpid()))
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	_ = os.Remove(tmpPath)

	if err := fn(tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}

	if err := ReplaceFile(tmpPath, absTarget); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
