package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"os"
	"path/filepath"
	"time"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	"github.com/mersikovs/GophKeeper/internal/shared/crypto"
	"github.com/mersikovs/GophKeeper/internal/shared/fsutil"
)

// FileService — сервис потокового шифрования и расшифровки файлов.
type FileService struct{}

// NewFileService создаёт FileService.
func NewFileService() *FileService {
	return &FileService{}
}

// StoredFileName генерирует уникальное имя для локально хранимого зашифрованного файла.
func StoredFileName() (string, error) {
	suffix, err := crypto.RandomHex(8)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d_%s.bin", time.Now().UnixNano(), suffix), nil
}

// Import шифрует поток исходного файла в файл dstDir/dstName и возвращает его
// описание. атомарно
// В FilePayload попадают StoredPath, OrigName  , Size
// (количество прочитанных байт) и MimeType по расширению исходного файла.
func (s *FileService) Import(ctx context.Context, srcPath, dstDir, dstName string, size int64, symKey []byte, onProgress func(float64)) (*domain.FilePayload, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	src, err := fsutil.Open(srcPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = src.Close() }()

	if err := os.MkdirAll(dstDir, 0700); err != nil {
		return nil, err
	}
	dstPath := filepath.Join(dstDir, dstName)

	reader := &progressReader{
		ctx:   ctx,
		r:     src,
		total: size,
		send:  onProgress,
	}

	var copied int64
	err = fsutil.WriteFileAtomic(dstPath, 0600, func(w io.Writer) error {
		var err error
		copied, err = crypto.EncryptStream(symKey, reader, w)
		return err
	})
	if err != nil {
		return nil, err
	}

	return &domain.FilePayload{
		StoredPath: dstPath,
		OrigName:   filepath.Base(srcPath),
		Size:       copied,
		MimeType:   mime.TypeByExtension(filepath.Ext(srcPath)),
	}, nil
}

// Restore расшифровывает поток из srcPath и атомарно записывает его в dstPath
func (s *FileService) Restore(ctx context.Context, srcPath, dstPath string, symKey []byte) error {
	slog.Debug("restoreFileCmd start")
	if err := ctx.Err(); err != nil {
		return err
	}
	src, err := fsutil.Open(srcPath)
	if err != nil {
		slog.Error("restore open src", "err", err)
		return err
	}
	defer func() { _ = src.Close() }()

	if err := os.MkdirAll(filepath.Dir(dstPath), 0700); err != nil {
		return err
	}

	var n int64
	err = fsutil.WriteFileAtomic(dstPath, 0600, func(w io.Writer) error {
		var err error
		n, err = crypto.DecryptStream(symKey, ctxReader{ctx: ctx, r: src}, w)
		return err
	})
	if err != nil {
		slog.Debug("restoreFileCmd done", "bytes", n, "err", err)
		return err
	}
	return nil
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (r ctxReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

type progressReader struct {
	ctx      context.Context
	r        io.Reader
	total    int64
	read     int64
	sent     int64
	send     func(float64)
	lastSent time.Time
}

func (p *progressReader) Read(b []byte) (int, error) {
	if err := p.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := p.r.Read(b)
	p.read += int64(n)
	if p.total > 0 && p.send != nil {
		now := time.Now()
		if p.read >= p.total ||
			p.lastSent.IsZero() ||
			now.Sub(p.lastSent) >= 50*time.Millisecond ||
			p.read-p.sent >= 8<<20 {
			pct := float64(p.read) / float64(p.total)
			if pct > 1 {
				pct = 1
			}
			p.send(pct)
			p.lastSent = now
			p.sent = p.read
		}
	}
	return n, err
}
