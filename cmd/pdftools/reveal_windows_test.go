//go:build windows

package main

import (
	"errors"
	"reflect"
	"testing"
)

func TestNormalizeShellPath(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "   ", want: ""},
		{name: "local", in: `C:\Users\kim\문서, 테스트\sample.pdf`, want: `C:\Users\kim\문서, 테스트\sample.pdf`},
		{name: "mapped drive root", in: `Z:\`, want: `Z:\`},
		{name: "mapped drive subpath", in: `Z:\공유 폴더\보고서 (최종).pdf`, want: `Z:\공유 폴더\보고서 (최종).pdf`},
		{name: "unc path", in: `\\nas\share\팀 폴더\report.pdf`, want: `\\nas\share\팀 폴더\report.pdf`},
		{name: "extended local", in: `\\?\C:\Temp\a,b\doc.pdf`, want: `C:\Temp\a,b\doc.pdf`},
		{name: "extended unc upper", in: `\\?\UNC\fileserver\share\a b\doc.pdf`, want: `\\fileserver\share\a b\doc.pdf`},
		{name: "extended unc lower", in: `\\?\unc\fileserver\share\doc.pdf`, want: `\\fileserver\share\doc.pdf`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeShellPath(tc.in); got != tc.want {
				t.Fatalf("normalizeShellPath(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestJoinUNCRoot(t *testing.T) {
	tests := []struct {
		remoteRoot string
		drivePath  string
		want       string
	}{
		{remoteRoot: `\\nas\share`, drivePath: `Z:\`, want: `\\nas\share`},
		{remoteRoot: `\\nas\share\`, drivePath: `Z:\`, want: `\\nas\share`},
		{remoteRoot: `\\nas\share`, drivePath: `Z:\docs\a b\file.pdf`, want: `\\nas\share\docs\a b\file.pdf`},
		{remoteRoot: `\\nas\share\`, drivePath: `Z:\docs\file.pdf`, want: `\\nas\share\docs\file.pdf`},
	}

	for _, tc := range tests {
		if got := joinUNCRoot(tc.remoteRoot, tc.drivePath); got != tc.want {
			t.Fatalf("joinUNCRoot(%q, %q) = %q, want %q", tc.remoteRoot, tc.drivePath, got, tc.want)
		}
	}
}

func TestBuildExplorerCmdLine(t *testing.T) {
	tests := []struct {
		name  string
		path  string
		isDir bool
		want  string
	}{
		{
			name:  "file with spaces and comma",
			path:  `Z:\공유 폴더\a, b\report.pdf`,
			isDir: false,
			want:  `explorer.exe /select,"Z:\공유 폴더\a, b\report.pdf"`,
		},
		{
			name:  "unc file with spaces",
			path:  `\\server\share\team docs\final.pdf`,
			isDir: false,
			want:  `explorer.exe /select,"\\server\share\team docs\final.pdf"`,
		},
		{
			name:  "directory with spaces",
			path:  `Z:\공유 폴더\sample_pages`,
			isDir: true,
			want:  `explorer.exe "Z:\공유 폴더\sample_pages"`,
		},
		{
			name:  "drive root directory",
			path:  `Z:\`,
			isDir: true,
			want:  `explorer.exe Z:\`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := buildExplorerCmdLine(tc.path, tc.isDir); got != tc.want {
				t.Fatalf("buildExplorerCmdLine(%q, %v) = %q, want %q", tc.path, tc.isDir, got, tc.want)
			}
		})
	}
}

func TestRevealWithDepsFallbacks(t *testing.T) {
	fail := errors.New("boom")

	t.Run("file direct success", func(t *testing.T) {
		var calls []string
		err := revealWithDeps(`Z:\folder\doc.pdf`, false, revealDeps{
			resolveUNC: func(p string) (string, bool) { return `\\nas\share\folder\doc.pdf`, true },
			selectFile: func(p string) error {
				calls = append(calls, "select:"+p)
				return nil
			},
			openDir:          func(d string) error { calls = append(calls, "openDir:"+d); return nil },
			fallbackExplorer: func(p string, isDir bool) error { calls = append(calls, "fallback:"+p); return nil },
		})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		want := []string{`select:Z:\folder\doc.pdf`}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	})

	t.Run("file mapped drive falls back to UNC select", func(t *testing.T) {
		var calls []string
		err := revealWithDeps(`Z:\folder\doc.pdf`, false, revealDeps{
			resolveUNC: func(p string) (string, bool) { return `\\nas\share\folder\doc.pdf`, true },
			selectFile: func(p string) error {
				calls = append(calls, "select:"+p)
				if p == `Z:\folder\doc.pdf` {
					return fail
				}
				return nil
			},
			openDir:          func(d string) error { calls = append(calls, "openDir:"+d); return nil },
			fallbackExplorer: func(p string, isDir bool) error { calls = append(calls, "fallback:"+p); return nil },
		})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		want := []string{`select:Z:\folder\doc.pdf`, `select:\\nas\share\folder\doc.pdf`}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	})

	t.Run("file falls back to parent dir ShellExecuteW", func(t *testing.T) {
		var calls []string
		err := revealWithDeps(`Z:\folder\doc.pdf`, false, revealDeps{
			resolveUNC: func(p string) (string, bool) { return `\\nas\share\folder\doc.pdf`, true },
			selectFile: func(p string) error {
				calls = append(calls, "select:"+p)
				return fail
			},
			openDir: func(d string) error {
				calls = append(calls, "openDir:"+d)
				return nil
			},
			fallbackExplorer: func(p string, isDir bool) error { calls = append(calls, "fallback:"+p); return nil },
		})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		want := []string{`select:Z:\folder\doc.pdf`, `select:\\nas\share\folder\doc.pdf`, `openDir:Z:\folder`}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	})

	t.Run("file falls back to UNC explorer then local explorer", func(t *testing.T) {
		var calls []string
		err := revealWithDeps(`Z:\folder\doc.pdf`, false, revealDeps{
			resolveUNC: func(p string) (string, bool) { return `\\nas\share\folder\doc.pdf`, true },
			selectFile: func(p string) error { calls = append(calls, "select:"+p); return fail },
			openDir:    func(d string) error { calls = append(calls, "openDir:"+d); return fail },
			fallbackExplorer: func(p string, isDir bool) error {
				calls = append(calls, "fallback:"+p)
				if p == `\\nas\share\folder\doc.pdf` {
					return fail
				}
				return nil
			},
		})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		want := []string{
			`select:Z:\folder\doc.pdf`,
			`select:\\nas\share\folder\doc.pdf`,
			`openDir:Z:\folder`,
			`openDir:\\nas\share\folder`,
			`fallback:\\nas\share\folder\doc.pdf`,
			`fallback:Z:\folder\doc.pdf`,
		}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	})

	t.Run("directory direct and UNC fallback", func(t *testing.T) {
		var calls []string
		err := revealWithDeps(`Z:\folder\out_pages`, true, revealDeps{
			resolveUNC: func(p string) (string, bool) { return `\\nas\share\folder\out_pages`, true },
			selectFile: func(p string) error { calls = append(calls, "select:"+p); return nil },
			openDir: func(d string) error {
				calls = append(calls, "openDir:"+d)
				if d == `Z:\folder\out_pages` {
					return fail
				}
				return nil
			},
			fallbackExplorer: func(p string, isDir bool) error { calls = append(calls, "fallback:"+p); return nil },
		})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		want := []string{`openDir:Z:\folder\out_pages`, `openDir:\\nas\share\folder\out_pages`}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	})

	t.Run("directory falls back to explorer", func(t *testing.T) {
		var calls []string
		err := revealWithDeps(`\\nas\share\out_pages`, true, revealDeps{
			resolveUNC:       func(p string) (string, bool) { return "", false },
			selectFile:       func(p string) error { return fail },
			openDir:          func(d string) error { calls = append(calls, "openDir:"+d); return fail },
			fallbackExplorer: func(p string, isDir bool) error { calls = append(calls, "fallback:"+p); return nil },
		})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		want := []string{`openDir:\\nas\share\out_pages`, `fallback:\\nas\share\out_pages`}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	})
}
