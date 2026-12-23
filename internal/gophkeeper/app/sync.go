package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	"github.com/mersikovs/GophKeeper/internal/shared/crypto"
	"github.com/mersikovs/GophKeeper/internal/shared/paths"
)

// SyncRepo — порт локального хранилища, нужный синхронизации
type SyncRepo interface {
	ListDirtyEntries(ctx context.Context, userID int64) ([]domain.Entry, error)
	GetEntryBySyncID(ctx context.Context, userID int64, syncID string) (domain.Entry, error)
	MarkSynced(ctx context.Context, userID int64, acks []domain.SyncAck) error
	ApplyPulledChange(ctx context.Context, userID int64, change domain.PulledChange) error
	AcceptPulledChange(ctx context.Context, userID int64, change domain.PulledChange, expectedRevision int64) error
	GetSyncState(ctx context.Context, userID int64) (domain.SyncState, error)
	GetLocalSyncStats(ctx context.Context, userID int64) (domain.LocalSyncStats, error)
	SetLastPulledSeq(ctx context.Context, userID, seq int64) error
	SetEntryBlobID(ctx context.Context, userID, entryID int64, blobID string, expectedRevision int64) (bool, error)
}

// RemoteSync — порт удалённой синхронизации и blob-хранилища.
type RemoteSync interface {
	Push(ctx context.Context, token, deviceID string, changes []domain.RecordChange) (domain.PushResult, error)
	Pull(ctx context.Context, token, deviceID string, sinceSeq int64) (domain.PullPage, error)
	Ack(ctx context.Context, token, deviceID string, appliedSeq int64) error
	State(ctx context.Context, token, deviceID string, sinceSeq int64) (domain.SyncStateResponse, error)
	UploadBlob(ctx context.Context, token, blobID, path string) error
	DownloadBlob(ctx context.Context, token, blobID, finalPath string) error
}

const (
	syncPushBatchSize  = 100
	syncPushBatchBytes = 8 << 20
	syncMaxCiphertext  = 8 << 20
	syncPullLimit      = 100
)

var errStaleBlobSnapshot = errors.New("снимок записи устарел во время загрузки blob")

// SyncSession — данные сессии, нужные операциям синхронизации: владелец, токен и
// симметричный ключ.
type SyncSession struct {
	UserID int64
	Token  string
	SymKey []byte
}

func (s *Sync) applyRemoteRecord(ctx context.Context, sess SyncSession, rec domain.SyncRecord) error {
	return s.applyRemoteRecordWithRevision(ctx, sess, rec, 0)
}

func (s *Sync) applyRemoteRecordWithRevision(ctx context.Context, sess SyncSession, rec domain.SyncRecord, expectedRevision int64) error {
	if rec.Deleted {
		return s.savePulledChange(ctx, sess, domain.PulledChange{
			SyncID:        rec.RecordID,
			ServerVersion: rec.Version,
			ChangeSeq:     rec.ChangeSeq,
			Deleted:       true,
			BlobID:        rec.BlobID,
		}, expectedRevision)
	}

	env, err := DecryptSyncEnvelope(s.codec, sess.SymKey, rec.RecordID, rec.Ciphertext)
	if err != nil {
		return err
	}
	if env.Kind == domain.KindFile && rec.BlobID != "" {
		rawPayload, err := crypto.Decrypt(sess.SymKey, env.Payload, nil)
		if err != nil {
			return errors.New("не удалось расшифровать файловый payload")
		}
		payload, err := s.codec.UnmarshalEntryPayload(rawPayload)
		if err != nil {
			return errors.New("повреждён файловый payload")
		}
		file := payload.File
		if file == nil {
			return errors.New("повреждены метаданные файла")
		}
		filesDir, err := paths.FilesDir(sess.UserID)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filesDir, 0700); err != nil {
			return err
		}
		finalPath := filepath.Join(filesDir, rec.BlobID+".bin")
		if err := s.remote.DownloadBlob(ctx, sess.Token, rec.BlobID, finalPath); err != nil {
			return err
		}
		file.StoredPath = finalPath
		newRaw, err := s.codec.MarshalEntryPayload(payload)
		if err != nil {
			return err
		}
		newPayload, err := crypto.Encrypt(sess.SymKey, newRaw, nil)
		if err != nil {
			return err
		}
		env.Payload = newPayload
	}

	return s.savePulledChange(ctx, sess, domain.PulledChange{
		SyncID:        rec.RecordID,
		Kind:          env.Kind,
		Title:         env.Title,
		Payload:       env.Payload,
		Metadata:      env.Metadata,
		ServerVersion: rec.Version,
		ChangeSeq:     rec.ChangeSeq,
		BlobID:        rec.BlobID,
	}, expectedRevision)
}

func (s *Sync) savePulledChange(ctx context.Context, sess SyncSession, change domain.PulledChange, expectedRevision int64) error {
	if expectedRevision > 0 {
		return s.repo.AcceptPulledChange(ctx, sess.UserID, change, expectedRevision)
	}
	return s.repo.ApplyPulledChange(ctx, sess.UserID, change)
}

func (s *Sync) uploadEntryBlob(ctx context.Context, sess SyncSession, e *domain.Entry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if e.Kind != domain.KindFile || e.Deleted {
		return nil
	}
	payload, err := DecryptEntryPayload(s.codec, sess.SymKey, *e)
	if err != nil {
		return err
	}
	file := payload.File
	if file == nil || file.StoredPath == "" {
		return fmt.Errorf("повреждена запись файла %q", e.Title)
	}
	if e.BlobID == "" {
		blobID, err := crypto.RandomHex(16)
		if err != nil {
			return err
		}
		applied, err := s.repo.SetEntryBlobID(ctx, sess.UserID, e.ID, blobID, e.Revision)
		if err != nil {
			return err
		}
		if !applied {
			return errStaleBlobSnapshot
		}
		e.BlobID = blobID
	}
	if err := s.remote.UploadBlob(ctx, sess.Token, e.BlobID, file.StoredPath); err != nil {
		return fmt.Errorf("ошибка загрузки файла %q: %w", e.Title, err)
	}
	return nil
}

func (s *Sync) uploadDirtyBlobs(ctx context.Context, sess SyncSession, dirty []domain.Entry) ([]domain.Entry, error) {
	uploaded := make([]domain.Entry, 0, len(dirty))
	for i := range dirty {
		if err := s.uploadEntryBlob(ctx, sess, &dirty[i]); err != nil {
			if errors.Is(err, errStaleBlobSnapshot) {
				continue
			}
			return nil, err
		}
		uploaded = append(uploaded, dirty[i])
	}
	return uploaded, nil
}

func (s *Sync) buildBatch(sess SyncSession, entries []domain.Entry, start int) ([]domain.RecordChange, []domain.Entry, int, error) {
	var batchEntries []domain.Entry
	var changes []domain.RecordChange
	batchBytes := 0
	i := start
	for i < len(entries) {
		e := entries[i]
		var ciphertext []byte
		var err error
		if !e.Deleted {
			ciphertext, err = EncryptSyncEnvelope(s.codec, sess.SymKey, e)
			if err != nil {
				return nil, nil, start, err
			}
			if len(ciphertext) > syncMaxCiphertext {
				return nil, nil, start, fmt.Errorf("запись %q слишком большая для синхронизации", e.Title)
			}
		}
		if len(changes) >= syncPushBatchSize {
			break
		}
		if len(changes) > 0 && batchBytes+len(ciphertext) > syncPushBatchBytes {
			break
		}
		blobID := ""
		if !e.Deleted {
			blobID = e.BlobID
		}
		changes = append(changes, domain.RecordChange{
			RecordID:    e.SyncID,
			BaseVersion: e.ServerVersion,
			Ciphertext:  ciphertext,
			Deleted:     e.Deleted,
			BlobID:      blobID,
			OpID:        e.OpID,
		})
		batchEntries = append(batchEntries, e)
		batchBytes += len(ciphertext)
		i++
	}
	return changes, batchEntries, i, nil
}

func (s *Sync) pushBatch(
	ctx context.Context,
	sess SyncSession,
	deviceID string,
	batchEntries []domain.Entry,
	changes []domain.RecordChange,
	addConflict func(local domain.Entry, version, seq int64, deleted bool, ciphertext []byte, blobID string),
) (int, error) {
	resp, err := s.remote.Push(ctx, sess.Token, deviceID, changes)
	if err != nil {
		return 0, err
	}
	byID := make(map[string]domain.Entry, len(batchEntries))
	for _, e := range batchEntries {
		byID[e.SyncID] = e
	}
	sent := 0
	var acks []domain.SyncAck
	for _, r := range resp.Results {
		local, ok := byID[r.RecordID]
		if !ok {
			continue
		}
		if r.Accepted {
			acks = append(acks, domain.SyncAck{
				SyncID:        r.RecordID,
				ServerVersion: r.Version,
				ChangeSeq:     r.ChangeSeq,
				LocalRevision: local.Revision,
			})
			sent++
		} else if addConflict != nil {
			addConflict(local, r.Version, r.ChangeSeq, r.Deleted, r.Ciphertext, r.BlobID)
		}
	}
	if len(acks) > 0 {
		if err := s.repo.MarkSynced(ctx, sess.UserID, acks); err != nil {
			return sent, err
		}
	}
	return sent, nil
}

// PushDirty отправляет на сервер локальные изменения, по  частям.
// принятые записи помечаются как синхронизированные отклоненные в конфликт
// Возвращает количество принятых, addConflict собирает конфликты
func (s *Sync) pushDirty(
	ctx context.Context,
	sess SyncSession,
	deviceID string,
	dirty []domain.Entry,
	addConflict func(local domain.Entry, version, seq int64, deleted bool, ciphertext []byte, blobID string),
) (int, error) {
	sent := 0
	for i := 0; i < len(dirty); {
		if err := ctx.Err(); err != nil {
			return sent, err
		}
		changes, batchEntries, next, err := s.buildBatch(sess, dirty, i)
		if err != nil {
			return sent, err
		}
		n, err := s.pushBatch(ctx, sess, deviceID, batchEntries, changes, addConflict)
		if err != nil {
			if !errors.Is(err, domain.ErrRemoteBlobNotFound) {
				return sent, err
			}
			// Перезаливает блоб текущего банча, если по какой то причине получает ошибку
			changes, batchEntries, err = s.reuploadBatchBlobs(ctx, sess, changes, batchEntries)
			if err != nil {
				return sent, err
			}
			if len(changes) == 0 {
				i = next
				continue
			}
			n, err = s.pushBatch(ctx, sess, deviceID, batchEntries, changes, addConflict)
			if err != nil {
				return sent, err
			}
		}
		sent += n
		i = next
	}
	return sent, nil
}

func (s *Sync) reuploadBatchBlobs(ctx context.Context, sess SyncSession, changes []domain.RecordChange, entries []domain.Entry) ([]domain.RecordChange, []domain.Entry, error) {
	filteredChanges := make([]domain.RecordChange, 0, len(changes))
	filteredEntries := make([]domain.Entry, 0, len(entries))
	for i := range entries {
		if err := s.uploadEntryBlob(ctx, sess, &entries[i]); err != nil {
			if errors.Is(err, errStaleBlobSnapshot) {
				continue
			}
			return nil, nil, err
		}
		change := changes[i]
		if entries[i].Kind == domain.KindFile && !entries[i].Deleted {
			change.BlobID = entries[i].BlobID
		}
		filteredChanges = append(filteredChanges, change)
		filteredEntries = append(filteredEntries, entries[i])
	}
	return filteredChanges, filteredEntries, nil
}

func (s *Sync) pullPage(
	ctx context.Context,
	sess SyncSession,
	deviceID string,
	dirtyByID map[string]domain.Entry,
	addConflict func(local domain.Entry, version, seq int64, deleted bool, ciphertext []byte, blobID string),
	since int64,
) (nextSince int64, pulled int, done bool, err error) {
	pageSince := since
	resp, err := s.remote.Pull(ctx, sess.Token, deviceID, since)
	if err != nil {
		return since, 0, false, err
	}
	records := resp.Records
	if len(records) == 0 {
		return since, 0, true, nil
	}

	appliedSince := since
	stopped := false
	for _, rec := range records {
		if err := ctx.Err(); err != nil {
			return since, pulled, false, err
		}
		if rec.RecordID == "" {
			continue
		}
		if local, ok := dirtyByID[rec.RecordID]; ok {
			if addConflict != nil {
				addConflict(local, rec.Version, rec.ChangeSeq, rec.Deleted, rec.Ciphertext, rec.BlobID)
			}
			stopped = true
			break
		}
		if err := s.applyRemoteRecord(ctx, sess, rec); err != nil {
			if errors.Is(err, domain.ErrLocalEntryChanged) {
				local, getErr := s.repo.GetEntryBySyncID(ctx, sess.UserID, rec.RecordID)
				if getErr != nil {
					return since, pulled, false, getErr
				}
				if addConflict != nil {
					addConflict(local, rec.Version, rec.ChangeSeq, rec.Deleted, rec.Ciphertext, rec.BlobID)
				}
				stopped = true
				break
			}
			return since, pulled, false, err
		}
		pulled++
		appliedSince = rec.ChangeSeq
	}

	if appliedSince > since {
		since = appliedSince
		if err := s.repo.SetLastPulledSeq(ctx, sess.UserID, since); err != nil {
			return since, pulled, false, err
		}
	}
	if stopped {
		return since, pulled, true, nil
	}

	if next := resp.NextSeq; next > since {
		since = next
		if err := s.repo.SetLastPulledSeq(ctx, sess.UserID, since); err != nil {
			return since, pulled, false, err
		}
	}
	if !resp.HasMore {
		return since, pulled, true, nil
	}
	if since <= pageSince {
		return since, pulled, true, nil
	}
	return since, pulled, false, nil
}

func (s *Sync) pullRemote(
	ctx context.Context,
	sess SyncSession,
	deviceID string,
	dirtyByID map[string]domain.Entry,
	addConflict func(local domain.Entry, version, seq int64, deleted bool, ciphertext []byte, blobID string),
) (lastSeq int64, pulled int, err error) {
	state, err := s.repo.GetSyncState(ctx, sess.UserID)
	if err != nil {
		return 0, 0, err
	}
	since := state.LastPulledSeq
	for {
		if err := ctx.Err(); err != nil {
			return since, pulled, err
		}
		next, n, done, err := s.pullPage(ctx, sess, deviceID, dirtyByID, addConflict, since)
		since = next
		pulled += n
		if err != nil {
			return since, pulled, err
		}
		if done {
			return since, pulled, nil
		}
	}
}

// SyncNotice — итог синхронизации
type SyncNotice int

const (
	// SyncNoticeComplete — синхронизация завершена без конфликтов.
	SyncNoticeComplete SyncNotice = iota
	// SyncNoticeConflicts — есть конфликты, требующие разрешения.
	SyncNoticeConflicts
)

// SyncResult — итог Sync.Run
type SyncResult struct {
	Sent      int
	Pulled    int
	Conflicts []Conflict
	Notice    SyncNotice
}

type conflictCollector struct {
	order []string
	byID  map[string]Conflict
}

func newConflictCollector() *conflictCollector {
	return &conflictCollector{byID: make(map[string]Conflict)}
}

func (c *conflictCollector) add(local domain.Entry, version, seq int64, deleted bool, ciphertext []byte, blobID string) {
	if _, ok := c.byID[local.SyncID]; !ok {
		c.order = append(c.order, local.SyncID)
	}
	c.byID[local.SyncID] = Conflict{
		SyncID:           local.SyncID,
		Local:            local,
		RemoteVersion:    version,
		RemoteChangeSeq:  seq,
		RemoteDeleted:    deleted,
		RemoteCiphertext: append([]byte(nil), ciphertext...),
		RemoteBlobID:     blobID,
	}
}

func (c *conflictCollector) list() []Conflict {
	out := make([]Conflict, 0, len(c.order))
	for _, id := range c.order {
		out = append(out, c.byID[id])
	}
	return out
}

// Sync — для синхронизации клиента
type Sync struct {
	repo    SyncRepo
	remote  RemoteSync
	devices DeviceIDProvider
	codec   Codec
}

// NewSync создаёт движок синхронизации с хранилищем, удалённым клиентом,
// провайдером device_id и codec
func NewSync(repo SyncRepo, remote RemoteSync, devices DeviceIDProvider, codec Codec) *Sync {
	return &Sync{repo: repo, remote: remote, devices: devices, codec: codec}
}

// Finalize формирует итог синхронизации если нет конфликтов применяет изменения на сервере.
//
// Если conflicts не пуст,   SyncNoticeConflicts
// Если конфликтов нет,  SyncNoticeComplete.
//
// Используется в конце Sync.Run.
func (s *Sync) Finalize(ctx context.Context, token, deviceID string, since int64, sent, pulled int, conflicts []Conflict) (SyncResult, error) {
	result := SyncResult{
		Sent:      sent,
		Pulled:    pulled,
		Conflicts: conflicts,
		Notice:    SyncNoticeComplete,
	}
	if len(conflicts) > 0 {
		result.Notice = SyncNoticeConflicts
		return result, nil
	}
	if err := s.remote.Ack(ctx, token, deviceID, since); err != nil {
		return SyncResult{Sent: sent, Pulled: pulled, Conflicts: conflicts}, err
	}
	return result, nil
}

// Run выполняет цикл синхронизации пользователя и сервера
//
// Конфликты собираються в течение всего цикла и возвращаются в SyncResult даже
// при ошибке на следующих шагах. Если конфликты есть, Finalize не вызывает Ack,
// а возвращает Notice = SyncNoticeConflicts.
//
// Используется и при ручной синхронизации.
func (s *Sync) Run(ctx context.Context, sess SyncSession) (SyncResult, error) {
	if err := ctx.Err(); err != nil {
		return SyncResult{}, err
	}
	if sess.Token == "" {
		return SyncResult{}, errors.New("no server token: sign in while the server is available")
	}
	deviceID, err := s.devices.EnsureDeviceID(sess.UserID)
	if err != nil {
		return SyncResult{}, err
	}

	dirty, err := s.repo.ListDirtyEntries(ctx, sess.UserID)
	if err != nil {
		return SyncResult{}, err
	}
	conflicts := newConflictCollector()
	addConflict := conflicts.add

	dirty, err = s.uploadDirtyBlobs(ctx, sess, dirty)
	if err != nil {
		return SyncResult{Conflicts: conflicts.list()}, err
	}

	sent, err := s.pushDirty(ctx, sess, deviceID, dirty, addConflict)
	if err != nil {
		return SyncResult{Sent: sent, Conflicts: conflicts.list()}, err
	}

	dirtyAfter, err := s.repo.ListDirtyEntries(ctx, sess.UserID)
	if err != nil {
		return SyncResult{Sent: sent, Conflicts: conflicts.list()}, err
	}
	dirtyByID := make(map[string]domain.Entry, len(dirtyAfter))
	for _, e := range dirtyAfter {
		dirtyByID[e.SyncID] = e
	}

	since, pulled, err := s.pullRemote(ctx, sess, deviceID, dirtyByID, addConflict)
	if err != nil {
		return SyncResult{Sent: sent, Pulled: pulled, Conflicts: conflicts.list()}, err
	}

	return s.Finalize(ctx, sess.Token, deviceID, since, sent, pulled, conflicts.list())
}

// ConflictNotice — результат разрешения конфликта.
type ConflictNotice int

const (
	// ConflictNoticeLocalSaved — локальная версия сохранена на сервере.
	ConflictNoticeLocalSaved ConflictNotice = iota
	// ConflictNoticeRemoteChanged — сервер снова изменил запись, конфликт обновлён.
	ConflictNoticeRemoteChanged
	// ConflictNoticeServerAccepted — серверная версия применена локально.
	ConflictNoticeServerAccepted
	// ConflictNoticeLocalChanged — локальная запись изменилась после снимка конфликта.
	ConflictNoticeLocalChanged
)

// ConflictResolution — результат разрешения конфликта.
type ConflictResolution struct {
	Updated *Conflict
	Notice  ConflictNotice
}

// ResolveLocal отправляет локальную версию конфликтной записи на сервер.
//
// Перед отправкой функция проверяет контекст и получает deviceID. Для неудалённой
// записи шифруется, а базовой версией указывает c.RemoteVersion;
// для удалённой записи данные не передаются.
// На сервер уходит одно изменение.
//
// Используется из UI-команды разрешения конфликта.
func (s *Sync) ResolveLocal(ctx context.Context, sess SyncSession, c Conflict) (ConflictResolution, error) {
	if err := ctx.Err(); err != nil {
		return ConflictResolution{}, err
	}
	deviceID, err := s.devices.EnsureDeviceID(sess.UserID)
	if err != nil {
		return ConflictResolution{}, err
	}
	current, err := s.repo.GetEntryBySyncID(ctx, sess.UserID, c.SyncID)
	if err != nil {
		return ConflictResolution{}, err
	}
	if current.Revision != c.Local.Revision {
		updated := c
		updated.Local = current
		return ConflictResolution{Updated: &updated, Notice: ConflictNoticeLocalChanged}, nil
	}
	var ciphertext []byte
	blobID := ""
	if !c.Local.Deleted {
		if c.Local.SyncID != c.SyncID {
			return ConflictResolution{}, errors.New("идентификатор записи конфликта не совпадает с локальной записью")
		}
		if c.Local.Kind == domain.KindFile {
			if current.Kind == domain.KindFile {
				c.Local.BlobID = current.BlobID
			}
			if err := s.uploadEntryBlob(ctx, sess, &c.Local); err != nil {
				if errors.Is(err, errStaleBlobSnapshot) {
					return s.localChangedConflict(ctx, sess, c)
				}
				return ConflictResolution{}, err
			}
		}
		ciphertext, err = EncryptSyncEnvelope(s.codec, sess.SymKey, c.Local)
		if err != nil {
			return ConflictResolution{}, err
		}
		blobID = c.Local.BlobID
	}
	change := domain.RecordChange{
		RecordID:    c.SyncID,
		BaseVersion: c.RemoteVersion,
		Ciphertext:  ciphertext,
		Deleted:     c.Local.Deleted,
		BlobID:      blobID,
		OpID:        c.Local.OpID,
	}
	resp, err := s.remote.Push(ctx, sess.Token, deviceID, []domain.RecordChange{change})
	if err != nil && errors.Is(err, domain.ErrRemoteBlobNotFound) && c.Local.Kind == domain.KindFile && !c.Local.Deleted {
		if uploadErr := s.uploadEntryBlob(ctx, sess, &c.Local); uploadErr != nil {
			if errors.Is(uploadErr, errStaleBlobSnapshot) {
				return s.localChangedConflict(ctx, sess, c)
			}
			return ConflictResolution{}, uploadErr
		}
		change.BlobID = c.Local.BlobID
		resp, err = s.remote.Push(ctx, sess.Token, deviceID, []domain.RecordChange{change})
	}
	if err != nil {
		return ConflictResolution{}, err
	}
	for _, r := range resp.Results {
		if r.RecordID != c.SyncID {
			continue
		}
		if r.Accepted {
			if err := s.repo.MarkSynced(ctx, sess.UserID, []domain.SyncAck{{
				SyncID:        c.SyncID,
				ServerVersion: r.Version,
				ChangeSeq:     r.ChangeSeq,
				LocalRevision: c.Local.Revision,
			}}); err != nil {
				return ConflictResolution{}, err
			}
			return ConflictResolution{Notice: ConflictNoticeLocalSaved}, nil
		}
		updated := c
		updated.RemoteVersion = r.Version
		updated.RemoteChangeSeq = r.ChangeSeq
		updated.RemoteDeleted = r.Deleted
		updated.RemoteCiphertext = append([]byte(nil), r.Ciphertext...)
		updated.RemoteBlobID = r.BlobID
		return ConflictResolution{Updated: &updated, Notice: ConflictNoticeRemoteChanged}, nil
	}
	return ConflictResolution{}, errors.New("сервер не вернул результат для записи")
}

// AcceptServer применяет серверную версию конфликтной записи к локальному
// хранилищу.
//
// Из переданного Conflict собирается domain.SyncRecord с удалёнными полями:
// SyncID, RemoteVersion, RemoteChangeSeq, RemoteDeleted, RemoteCiphertext и
// RemoteBlobID. Затем вызывается applyRemoteRecord: он расшифровывает конверт,
// при необходимости скачивает файл и сохраняет запись. Получать deviceID и
// отправлять Push при этом не нужно.
//
// При успехе возвращает ConflictNoticeServerAccepted. Если применить запись не
// удалось — неверный ключ, ошибка скачивания или репозитория — возвращает ошибку.
//
// Используется из UI-команды разрешения конфликта.
func (s *Sync) AcceptServer(ctx context.Context, sess SyncSession, c Conflict) (ConflictResolution, error) {
	if err := ctx.Err(); err != nil {
		return ConflictResolution{}, err
	}
	current, err := s.repo.GetEntryBySyncID(ctx, sess.UserID, c.SyncID)
	if err != nil {
		return ConflictResolution{}, err
	}
	if current.Revision != c.Local.Revision {
		return localChangedResolution(c, current), nil
	}
	rec := domain.SyncRecord{
		RecordID:   c.SyncID,
		Version:    c.RemoteVersion,
		ChangeSeq:  c.RemoteChangeSeq,
		Deleted:    c.RemoteDeleted,
		Ciphertext: c.RemoteCiphertext,
		BlobID:     c.RemoteBlobID,
	}
	if err := s.applyRemoteRecordWithRevision(ctx, sess, rec, c.Local.Revision); err != nil {
		if errors.Is(err, domain.ErrLocalEntryChanged) {
			current, getErr := s.repo.GetEntryBySyncID(ctx, sess.UserID, c.SyncID)
			if getErr != nil {
				return ConflictResolution{}, getErr
			}
			return localChangedResolution(c, current), nil
		}
		return ConflictResolution{}, err
	}
	return ConflictResolution{Notice: ConflictNoticeServerAccepted}, nil
}

func (s *Sync) localChangedConflict(ctx context.Context, sess SyncSession, c Conflict) (ConflictResolution, error) {
	current, err := s.repo.GetEntryBySyncID(ctx, sess.UserID, c.SyncID)
	if err != nil {
		return ConflictResolution{}, err
	}
	return localChangedResolution(c, current), nil
}

func localChangedResolution(c Conflict, current domain.Entry) ConflictResolution {
	updated := c
	updated.Local = current
	return ConflictResolution{Updated: &updated, Notice: ConflictNoticeLocalChanged}
}
