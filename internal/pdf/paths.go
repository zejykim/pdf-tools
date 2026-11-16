package pdf

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// UniqueFilePath returns path if it does not exist, otherwise appends _1, _2, ... before the extension.
func UniqueFilePath(path string) string {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return path
	}
	dir := filepath.Dir(path)
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(filepath.Base(path), ext)
	for i := 1; i < 10000; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s_%d%s", base, i, ext))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return path
}

// UniqueDirPath returns dir if it does not exist, otherwise appends _1, _2, ...
func UniqueDirPath(dir string) string {
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return dir
	}
	parent := filepath.Dir(dir)
	base := filepath.Base(dir)
	for i := 1; i < 10000; i++ {
		candidate := filepath.Join(parent, fmt.Sprintf("%s_%d", base, i))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return dir
}

// FileStem returns the filename without its extension.
func FileStem(path string) string {
	base := filepath.Base(path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// ResolveOutputFile determines the target output PDF path while protecting the original file by default.
func ResolveOutputFile(inputPath, outputPath, suffix string, overwrite bool) (string, error) {
	if overwrite {
		return inputPath, nil
	}
	if strings.TrimSpace(outputPath) != "" {
		abs, err := filepath.Abs(outputPath)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return "", err
		}
		return abs, nil
	}
	dir := filepath.Dir(inputPath)
	stem := FileStem(inputPath)
	candidate := filepath.Join(dir, stem+suffix+".pdf")
	return UniqueFilePath(candidate), nil
}

// ResolveMergeOutput determines the output path for merging multiple PDFs.
func ResolveMergeOutput(firstInputPath, outputPath string) (string, error) {
	if strings.TrimSpace(outputPath) != "" {
		abs, err := filepath.Abs(outputPath)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return "", err
		}
		return abs, nil
	}
	dir := filepath.Dir(firstInputPath)
	stem := FileStem(firstInputPath)
	return UniqueFilePath(filepath.Join(dir, stem+"_merged.pdf")), nil
}

// ResolveImagesToPDFOutput determines the output path for images-to-PDF conversion.
func ResolveImagesToPDFOutput(firstImagePath, outputPath string) (string, error) {
	if strings.TrimSpace(outputPath) != "" {
		abs, err := filepath.Abs(outputPath)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return "", err
		}
		return abs, nil
	}
	dir := filepath.Dir(firstImagePath)
	return UniqueFilePath(filepath.Join(dir, "images_combined.pdf")), nil
}

// ResolveOutputDir ensures a target directory exists for split PDFs or rendered images.
func ResolveOutputDir(inputPath, outputDir, defaultSuffix string) (string, error) {
	var dir string
	if strings.TrimSpace(outputDir) != "" {
		abs, err := filepath.Abs(outputDir)
		if err != nil {
			return "", err
		}
		dir = abs
	} else {
		parent := filepath.Dir(inputPath)
		stem := FileStem(inputPath)
		dir = UniqueDirPath(filepath.Join(parent, stem+defaultSuffix))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// WithSafeOutput executes fn writing to a temporary file in targetOut's directory,
// then atomically moves it to targetOut. This safely handles overwrite=true on Windows.
func WithSafeOutput(targetOut string, fn func(tmpOut string) error) error {
	dir := filepath.Dir(targetOut)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(dir, ".pdftools_tmp_*.pdf")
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

	if err := os.Rename(tmpPath, targetOut); err != nil {
		// On Windows, if destination exists in rare edge cases, remove then rename.
		_ = os.Remove(targetOut)
		if err2 := os.Rename(tmpPath, targetOut); err2 != nil {
			_ = os.Remove(tmpPath)
			return err2
		}
	}
	return nil
}

