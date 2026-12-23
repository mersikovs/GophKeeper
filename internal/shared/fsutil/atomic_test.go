package fsutil

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func atomicTempFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir %s: %v", dir, err)
	}
	var temps []string
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") && strings.Contains(name, ".tmp-") {
			temps = append(temps, name)
		}
	}
	return temps
}

func TestWriteFileAtomicSuccess(t *testing.T) {
	tests := []struct {
		name     string
		initial  []byte
		perm     os.FileMode
		content  []byte
		wantRead []byte
	}{
		{
			name:     "new file",
			perm:     0600,
			content:  []byte("new content"),
			wantRead: []byte("new content"),
		},
		{
			name:     "replace existing file",
			initial:  []byte("old content"),
			perm:     0600,
			content:  []byte("new content"),
			wantRead: []byte("new content"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "file.txt")
			if tt.initial != nil {
				// #nosec G304 -- это не ввод пользователя, тестовая директория.
				if err := os.WriteFile(path, tt.initial, 0600); err != nil {
					t.Fatalf("write initial file: %v", err)
				}
			}

			err := WriteFileAtomic(path, tt.perm, func(w io.Writer) error {
				_, err := w.Write(tt.content)
				return err
			})
			if err != nil {
				t.Fatalf("WriteFileAtomic: %v", err)
			}
			// #nosec G304 -- это не ввод пользователя, тестовая директория.
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read result: %v", err)
			}
			if !bytes.Equal(got, tt.wantRead) {
				t.Fatalf("content = %q, want %q", got, tt.wantRead)
			}
			if runtime.GOOS != "windows" {
				info, err := os.Stat(path)
				if err != nil {
					t.Fatalf("stat result: %v", err)
				}
				if info.Mode().Perm() != tt.perm {
					t.Fatalf("file mode = %o, want %o", info.Mode().Perm(), tt.perm)
				}
			}
			if temps := atomicTempFiles(t, dir); len(temps) != 0 {
				t.Fatalf("temp files left after success: %v", temps)
			}
		})
	}
}

func TestWriteFileAtomicWriteErrorKeepsExistingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file.txt")
	oldContent := []byte("old content")
	if err := os.WriteFile(path, oldContent, 0600); err != nil {
		t.Fatalf("write initial file: %v", err)
	}
	writeErr := errors.New("write failed")

	err := WriteFileAtomic(path, 0600, func(w io.Writer) error {
		_, _ = w.Write([]byte("partial"))
		return writeErr
	})
	if !errors.Is(err, writeErr) {
		t.Fatalf("WriteFileAtomic err = %v, want %v", err, writeErr)
	}
	// #nosec G304 -- это не ввод пользователя, тестовая директория.
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read existing file: %v", err)
	}
	if !bytes.Equal(got, oldContent) {
		t.Fatalf("content = %q, want %q", got, oldContent)
	}
	if temps := atomicTempFiles(t, dir); len(temps) != 0 {
		t.Fatalf("temp files left after write error: %v", temps)
	}
}

func TestWriteFileAtomicMissingDir(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "missing", "file.txt")

	err := WriteFileAtomic(path, 0600, func(w io.Writer) error {
		_, err := w.Write([]byte("content"))
		return err
	})
	if err == nil {
		t.Fatal("expected error for missing parent directory")
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("target should not exist, stat err = %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Dir(path)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("missing directory should not be created, stat err = %v", statErr)
	}
}

func TestWriteFileAtomicRenameErrorCleansTemp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "target-dir")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatalf("mkdir target: %v", err)
	}

	err := WriteFileAtomic(path, 0600, func(w io.Writer) error {
		_, err := w.Write([]byte("content"))
		return err
	})
	if err == nil {
		t.Fatal("expected rename error when target is a directory")
	}
	info, statErr := os.Stat(path)
	if statErr != nil || !info.IsDir() {
		t.Fatalf("target directory should remain, info=%v err=%v", info, statErr)
	}
	if temps := atomicTempFiles(t, dir); len(temps) != 0 {
		t.Fatalf("temp files left after rename error: %v", temps)
	}
}

func TestCleanupAtomicTempFilesSkipsSymlink(t *testing.T) {
	root := t.TempDir()
	targetDir := t.TempDir()
	target := filepath.Join(targetDir, "target.txt")
	if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
		t.Fatalf("write target: %v", err)
	}
	link := filepath.Join(root, ".link.tmp-1")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	realTemp := filepath.Join(root, ".real.tmp-1")
	if err := os.WriteFile(realTemp, []byte("temp"), 0600); err != nil {
		t.Fatalf("write real temp: %v", err)
	}

	removed, err := CleanupAtomicTempFiles(root)
	if err != nil {
		t.Fatalf("CleanupAtomicTempFiles: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	if _, err := os.Lstat(link); err != nil {
		t.Fatalf("symlink should remain: %v", err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("symlink target should remain: %v", err)
	}
	if _, err := os.Stat(realTemp); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("real temp should be removed, stat err = %v", err)
	}
}

func TestCleanupAtomicTempFilesFiltersNames(t *testing.T) {
	root := t.TempDir()
	remove := filepath.Join(root, ".file.tmp-1")
	keep := []string{
		filepath.Join(root, "plain.tmp-1"),
		filepath.Join(root, ".hidden"),
		filepath.Join(root, "normal.txt"),
	}
	if err := os.WriteFile(remove, []byte("temp"), 0600); err != nil {
		t.Fatalf("write temp: %v", err)
	}
	for _, path := range keep {
		if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}

	removed, err := CleanupAtomicTempFiles(root)
	if err != nil {
		t.Fatalf("CleanupAtomicTempFiles: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	if _, err := os.Stat(remove); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temp should be removed, stat err = %v", err)
	}
	for _, path := range keep {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("file %s should remain: %v", path, err)
		}
	}
}

func TestCleanupAtomicTempFilesAggregatesErrors(t *testing.T) {
	root := t.TempDir()
	deniedA := errors.New("access denied A")
	deniedB := errors.New("access denied B")
	failA := filepath.Join(root, ".denied-a.tmp-1")
	failB := filepath.Join(root, ".denied-b.tmp-1")
	okA := filepath.Join(root, ".ok-a.tmp-1")
	okB := filepath.Join(root, ".ok-b.tmp-1")
	for _, path := range []string{failA, failB, okA, okB} {
		if err := os.WriteFile(path, []byte("temp"), 0600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}

	originalRemove := removeFile
	removeFile = func(path string) error {
		switch filepath.Base(path) {
		case filepath.Base(failA):
			return deniedA
		case filepath.Base(failB):
			return deniedB
		default:
			return originalRemove(path)
		}
	}
	t.Cleanup(func() { removeFile = originalRemove })

	removed, err := CleanupAtomicTempFiles(root)
	if !errors.Is(err, deniedA) || !errors.Is(err, deniedB) {
		t.Fatalf("err = %v, want joined errors %v and %v", err, deniedA, deniedB)
	}
	if removed != 2 {
		t.Fatalf("removed = %d, want 2", removed)
	}
	for _, path := range []string{failA, failB} {
		if _, statErr := os.Stat(path); statErr != nil {
			t.Fatalf("failed file %s should remain: %v", path, statErr)
		}
	}
	for _, path := range []string{okA, okB} {
		if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("ok file %s should be removed, stat err = %v", path, statErr)
		}
	}
}

func TestCleanupAtomicTempFiles(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "devices", "1")
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	dirNamedLikeTemp := filepath.Join(root, ".dir.tmp-1")
	if err := os.MkdirAll(dirNamedLikeTemp, 0700); err != nil {
		t.Fatalf("MkdirAll dir temp: %v", err)
	}

	removePaths := []string{
		filepath.Join(root, ".device_id.tmp-123"),
		filepath.Join(nested, ".device_id.tmp-abc"),
	}
	keepPaths := []string{
		filepath.Join(root, "device_id"),
		filepath.Join(root, "blob.bin.part"),
		filepath.Join(root, ".hidden"),
		filepath.Join(nested, ".keep.tmp"),
		filepath.Join(dirNamedLikeTemp, "file"),
	}
	for _, p := range removePaths {
		if err := os.WriteFile(p, []byte("temp"), 0600); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}
	for _, p := range keepPaths {
		if err := os.WriteFile(p, []byte("keep"), 0600); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}

	removed, err := CleanupAtomicTempFiles(root)
	if err != nil {
		t.Fatalf("CleanupAtomicTempFiles: %v", err)
	}
	if removed != len(removePaths) {
		t.Fatalf("removed = %d, want %d", removed, len(removePaths))
	}
	for _, p := range removePaths {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("temp file %s still exists, err = %v", p, err)
		}
	}
	for _, p := range keepPaths {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("kept file %s missing: %v", p, err)
		}
	}
	if info, err := os.Stat(dirNamedLikeTemp); err != nil || !info.IsDir() {
		t.Fatalf("directory %s should be preserved, info=%v err=%v", dirNamedLikeTemp, info, err)
	}
}

func TestCleanupAtomicTempFilesMissingRoot(t *testing.T) {
	removed, err := CleanupAtomicTempFiles(filepath.Join(t.TempDir(), "missing"))
	if err != nil {
		t.Fatalf("CleanupAtomicTempFiles: %v", err)
	}
	if removed != 0 {
		t.Fatalf("removed = %d, want 0", removed)
	}
}
