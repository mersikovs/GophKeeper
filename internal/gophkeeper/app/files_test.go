package app

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/shared/crypto"
)

func TestStoredFileName(t *testing.T) {
	name, err := StoredFileName()
	if err != nil {
		t.Fatalf("StoredFileName: %v", err)
	}
	if !strings.HasSuffix(name, ".bin") {
		t.Fatalf("name = %q, want .bin suffix", name)
	}
	parts := strings.SplitN(strings.TrimSuffix(name, ".bin"), "_", 2)
	if len(parts) != 2 || len(parts[1]) != 16 {
		t.Fatalf("name = %q, want timestamp_16hex.bin", name)
	}
	for _, r := range parts[0] {
		if r < '0' || r > '9' {
			t.Fatalf("name = %q, timestamp must be digits", name)
		}
	}
}

func TestFileServiceImport(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "note.txt")
	content := []byte("hello file content")
	if err := os.WriteFile(srcPath, content, 0600); err != nil {
		t.Fatalf("write src: %v", err)
	}
	dstDir := filepath.Join(dir, "files")
	symKey := testSymKey()

	var progress []float64
	file, err := NewFileService().Import(context.Background(), srcPath, dstDir, "stored.bin", int64(len(content)), symKey, func(p float64) {
		progress = append(progress, p)
	})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if file.StoredPath != filepath.Join(dstDir, "stored.bin") {
		t.Fatalf("StoredPath = %q", file.StoredPath)
	}
	if file.OrigName != "note.txt" {
		t.Fatalf("OrigName = %q, want note.txt", file.OrigName)
	}
	if file.Size != int64(len(content)) {
		t.Fatalf("Size = %d, want %d", file.Size, len(content))
	}
	if len(progress) == 0 || progress[len(progress)-1] != 1.0 {
		t.Fatalf("progress = %v, want final 1.0", progress)
	}

	f, err := os.Open(file.StoredPath)
	if err != nil {
		t.Fatalf("open stored: %v", err)
	}
	defer func() { _ = f.Close() }()
	var restored bytes.Buffer
	if _, err := crypto.DecryptStream(symKey, f, &restored); err != nil {
		t.Fatalf("DecryptStream: %v", err)
	}
	if !bytes.Equal(restored.Bytes(), content) {
		t.Fatal("decrypted stored file does not match source")
	}
}

func TestFileServiceImportProgressWithSize(t *testing.T) {
	content := []byte("hello file content")
	actualSize := int64(len(content))
	tests := []struct {
		name           string
		size           int64
		wantNoProgress bool
		wantFinal      float64
	}{
		{
			name:           "zero size",
			size:           0,
			wantNoProgress: true,
		},
		{
			name:           "negative size",
			size:           -1,
			wantNoProgress: true,
		},
		{
			name:      "size smaller than actual",
			size:      actualSize - 5,
			wantFinal: 1.0,
		},
		{
			name:      "exact size",
			size:      actualSize,
			wantFinal: 1.0,
		},
		{
			name:      "size larger than actual",
			size:      actualSize + 82,
			wantFinal: float64(actualSize) / float64(actualSize+82),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			srcPath := filepath.Join(dir, "note.txt")
			if err := os.WriteFile(srcPath, content, 0600); err != nil {
				t.Fatalf("write src: %v", err)
			}
			dstDir := filepath.Join(dir, "files")
			var progress []float64

			file, err := NewFileService().Import(
				context.Background(),
				srcPath,
				dstDir,
				"stored.bin",
				tt.size,
				testSymKey(),
				func(p float64) { progress = append(progress, p) },
			)
			if err != nil {
				t.Fatalf("Import: %v", err)
			}
			if file.Size != actualSize {
				t.Fatalf("Size = %d, want %d", file.Size, actualSize)
			}
			if tt.wantNoProgress {
				if len(progress) != 0 {
					t.Fatalf("progress = %v, want no progress callbacks", progress)
				}
				return
			}
			if len(progress) == 0 {
				t.Fatal("expected progress callbacks")
			}
			for _, p := range progress {
				if p < 0 || p > 1 {
					t.Fatalf("progress value %v out of [0, 1]: %v", p, progress)
				}
			}
			if got := progress[len(progress)-1]; math.Abs(got-tt.wantFinal) > 1e-9 {
				t.Fatalf("final progress = %v, want %v", got, tt.wantFinal)
			}
		})
	}
}

func TestFileServiceImportCanceled(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "big.bin")
	content := bytes.Repeat([]byte("x"), 2<<20)
	if err := os.WriteFile(srcPath, content, 0600); err != nil {
		t.Fatalf("write src: %v", err)
	}
	dstDir := filepath.Join(dir, "files")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	_, err := NewFileService().Import(ctx, srcPath, dstDir, "stored.bin", int64(len(content)), testSymKey(), func(float64) {
		cancel()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Import err = %v, want context.Canceled", err)
	}
	entries, err := os.ReadDir(dstDir)
	if err != nil {
		t.Fatalf("read dst dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("dst dir not clean after canceled import: %v", entries)
	}
}

func TestFileServiceRestoreCanceled(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "note.txt")
	content := []byte("hello file content")
	if err := os.WriteFile(srcPath, content, 0600); err != nil {
		t.Fatalf("write src: %v", err)
	}
	dstDir := filepath.Join(dir, "files")
	symKey := testSymKey()
	file, err := NewFileService().Import(context.Background(), srcPath, dstDir, "stored.bin", int64(len(content)), symKey, nil)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}

	restorePath := filepath.Join(dir, "restored.txt")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = NewFileService().Restore(ctx, file.StoredPath, restorePath, symKey)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Restore err = %v, want context.Canceled", err)
	}
	if _, statErr := os.Stat(restorePath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("restored file should not exist after cancellation, stat err = %v", statErr)
	}
}

func TestFileServiceRestoreErrors(t *testing.T) {
	validEncrypted := func(t *testing.T, dir string, content, key []byte) string {
		t.Helper()
		srcPath := filepath.Join(dir, "source.bin")
		if err := os.WriteFile(srcPath, content, 0600); err != nil {
			t.Fatalf("write source: %v", err)
		}
		file, err := NewFileService().Import(
			context.Background(), srcPath, filepath.Join(dir, "stored"), "stored.bin", int64(len(content)), key, nil,
		)
		if err != nil {
			t.Fatalf("Import: %v", err)
		}
		return file.StoredPath
	}
	mutate := func(t *testing.T, path string, fn func([]byte) []byte) {
		t.Helper()
		// #nosec G304 -- это не ввод пользователя, тестовая директория.
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read encrypted file: %v", err)
		}
		if err := os.WriteFile(path, fn(data), 0600); err != nil {
			t.Fatalf("write encrypted file: %v", err)
		}
	}

	tests := []struct {
		name    string
		prepare func(t *testing.T, dir string) (srcPath string, key []byte)
		wantErr error
	}{
		{
			name: "missing source",
			prepare: func(_ *testing.T, dir string) (string, []byte) {
				return filepath.Join(dir, "missing.bin"), testSymKey()
			},
			wantErr: os.ErrNotExist,
		},
		{
			name: "wrong key",
			prepare: func(t *testing.T, dir string) (string, []byte) {
				path := validEncrypted(t, dir, []byte("secret"), testSymKey())
				return path, make([]byte, 32)
			},
			wantErr: crypto.ErrStreamCorrupt,
		},
		{
			name: "corrupted header",
			prepare: func(t *testing.T, dir string) (string, []byte) {
				key := testSymKey()
				path := validEncrypted(t, dir, []byte("secret"), key)
				mutate(t, path, func(data []byte) []byte {
					data[0] ^= 0xff
					return data
				})
				return path, key
			},
			wantErr: crypto.ErrStreamInvalidHeader,
		},
		{
			name: "corrupted ciphertext",
			prepare: func(t *testing.T, dir string) (string, []byte) {
				key := testSymKey()
				path := validEncrypted(t, dir, []byte("secret"), key)
				mutate(t, path, func(data []byte) []byte {
					data[len(data)-1] ^= 0xff
					return data
				})
				return path, key
			},
			wantErr: crypto.ErrStreamCorrupt,
		},
		{
			name: "truncated file",
			prepare: func(t *testing.T, dir string) (string, []byte) {
				key := testSymKey()
				path := validEncrypted(t, dir, []byte("secret"), key)
				info, err := os.Stat(path)
				if err != nil {
					t.Fatalf("stat encrypted file: %v", err)
				}
				if err := os.Truncate(path, info.Size()/2); err != nil {
					t.Fatalf("truncate encrypted file: %v", err)
				}
				return path, key
			},
			wantErr: crypto.ErrStreamTooShort,
		},
		{
			name: "corrupted second chunk",
			prepare: func(t *testing.T, dir string) (string, []byte) {
				key := testSymKey()
				content := bytes.Repeat([]byte("x"), crypto.ChunkSize+100)
				path := validEncrypted(t, dir, content, key)
				mutate(t, path, func(data []byte) []byte {
					const (
						headerLen = 8
						lengthLen = 4
						nonceLen  = 24
						tagLen    = 16
					)
					firstChunkLen := lengthLen + crypto.ChunkSize + nonceLen + tagLen
					offset := headerLen + firstChunkLen + lengthLen + nonceLen + 10
					if offset >= len(data) {
						t.Fatalf("unexpected encrypted file length %d", len(data))
					}
					data[offset] ^= 0xff
					return data
				})
				return path, key
			},
			wantErr: crypto.ErrStreamCorrupt,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			srcPath, key := tt.prepare(t, dir)
			dstPath := filepath.Join(dir, "restored", "out.txt")

			err := NewFileService().Restore(context.Background(), srcPath, dstPath, key)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Restore err = %v, want %v", err, tt.wantErr)
			}
			if _, statErr := os.Stat(dstPath); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("dstPath should not exist, stat err = %v", statErr)
			}
			if entries, readErr := os.ReadDir(filepath.Dir(dstPath)); readErr == nil && len(entries) != 0 {
				t.Fatalf("output dir should be clean after failed restore: %v", entries)
			}
		})
	}
}

func TestFileServiceImportMissingSource(t *testing.T) {
	dir := t.TempDir()
	dstDir := filepath.Join(dir, "files")
	srcPath := filepath.Join(dir, "missing.txt")

	_, err := NewFileService().Import(context.Background(), srcPath, dstDir, "stored.bin", 10, testSymKey(), nil)
	if err == nil {
		t.Fatal("expected error for missing source")
	}
	if _, statErr := os.Stat(filepath.Join(dstDir, "stored.bin")); !os.IsNotExist(statErr) {
		t.Fatalf("destination should not exist, stat err = %v", statErr)
	}
}

func TestFileServiceImportEncryptError(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(srcPath, []byte("data"), 0600); err != nil {
		t.Fatalf("write src: %v", err)
	}
	dstDir := filepath.Join(dir, "files")

	_, err := NewFileService().Import(context.Background(), srcPath, dstDir, "stored.bin", 4, []byte{1, 2, 3}, nil)
	if err == nil {
		t.Fatal("expected encryption error")
	}
	if _, statErr := os.Stat(filepath.Join(dstDir, "stored.bin")); !os.IsNotExist(statErr) {
		t.Fatalf("destination should not exist, stat err = %v", statErr)
	}
}

func TestFileServiceImportRestoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "note.txt")
	content := []byte("round-trip file content")
	if err := os.WriteFile(srcPath, content, 0600); err != nil {
		t.Fatalf("write src: %v", err)
	}
	symKey := testSymKey()
	svc := NewFileService()

	file, err := svc.Import(context.Background(), srcPath, filepath.Join(dir, "files"), "stored.bin", int64(len(content)), symKey, nil)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	dstPath := filepath.Join(dir, "restored", "restored.txt")
	if err := svc.Restore(context.Background(), file.StoredPath, dstPath, symKey); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	// #nosec G304 -- это не ввод пользователя, тестовая директория.
	got, err := os.ReadFile(dstPath)
	if err != nil {
		t.Fatalf("read restored: %v", err)
	}
	if !bytes.Equal(got, content) {
		t.Fatal("restored file does not match original")
	}
}

func TestFileServiceRestoreWrongKey(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(srcPath, []byte("data"), 0600); err != nil {
		t.Fatalf("write src: %v", err)
	}
	svc := NewFileService()
	file, err := svc.Import(context.Background(), srcPath, filepath.Join(dir, "files"), "stored.bin", 4, testSymKey(), nil)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	otherKey := make([]byte, 32)
	dstPath := filepath.Join(dir, "restored", "out.txt")
	if err := svc.Restore(context.Background(), file.StoredPath, dstPath, otherKey); err == nil {
		t.Fatal("expected error for wrong key")
	}
	if _, statErr := os.Stat(dstPath); !os.IsNotExist(statErr) {
		t.Fatalf("restored file should not exist, stat err = %v", statErr)
	}
}
