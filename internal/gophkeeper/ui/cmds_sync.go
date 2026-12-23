package ui

import (
	"context"
	"errors"
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
)

type syncDoneMsg struct {
	notice    string
	conflicts []app.Conflict
	err       error
}

type syncStatusMsg struct {
	localActive  int64
	localClean   int64
	pendingPush  int64
	serverActive int64
	pendingPull  int64
	percent      int
	err          error
}

type conflictResolvedMsg struct {
	syncID  string
	updated *app.Conflict
	notice  string
	err     error
}

func syncStatusCmd(ctx context.Context, st Store, client Remote, devices Devices, token string, userID int64) tea.Cmd {
	return func() tea.Msg {
		if token == "" {
			return syncStatusMsg{err: errors.New("no server token")}
		}
		deviceID, err := devices.EnsureDeviceID(userID)
		if err != nil {
			return syncStatusMsg{err: err}
		}
		local, err := st.GetLocalSyncStats(ctx, userID)
		if err != nil {
			return syncStatusMsg{err: err}
		}
		state, err := st.GetSyncState(ctx, userID)
		if err != nil {
			return syncStatusMsg{err: err}
		}
		resp, err := client.State(ctx, token, deviceID, state.LastPulledSeq)
		if err != nil {
			return syncStatusMsg{err: err}
		}

		status := app.CalculateSyncStatus(local, resp.ServerActiveRecords, resp.ChangesSince)
		return syncStatusMsg{
			localActive:  status.LocalActive,
			localClean:   status.LocalClean,
			pendingPush:  status.PendingPush,
			serverActive: status.ServerActive,
			pendingPull:  status.PendingPull,
			percent:      status.Percent,
		}
	}
}

func syncCmd(ctx context.Context, st Store, symKey []byte, client Remote, devices Devices, codec app.Codec, serverToken string, userID int64) tea.Cmd {
	return func() tea.Msg {
		sess := app.SyncSession{UserID: userID, Token: serverToken, SymKey: symKey}
		res, err := app.NewSync(st, client, devices, codec).Run(ctx, sess)
		if err != nil {
			return syncDoneMsg{err: err, conflicts: res.Conflicts}
		}
		return syncDoneMsg{notice: syncNoticeText(res), conflicts: res.Conflicts}
	}
}

func syncNoticeText(res app.SyncResult) string {
	switch res.Notice {
	case app.SyncNoticeConflicts:
		return fmt.Sprintf("Обнаружены конфликты: %d", len(res.Conflicts))
	default:
		return fmt.Sprintf("Синхронизация завершена: отправлено %d, получено %d", res.Sent, res.Pulled)
	}
}

func resolveConflictLocalCmd(ctx context.Context, st Store, symKey []byte, client Remote, devices Devices, codec app.Codec, serverToken string, userID int64, c app.Conflict) tea.Cmd {
	return func() tea.Msg {
		sess := app.SyncSession{UserID: userID, Token: serverToken, SymKey: symKey}
		res, err := app.NewSync(st, client, devices, codec).ResolveLocal(ctx, sess, c)
		return conflictResolvedMsgFor(c.SyncID, res, err)
	}
}

func acceptServerConflictCmd(ctx context.Context, st Store, symKey []byte, client Remote, devices Devices, codec app.Codec, serverToken string, userID int64, c app.Conflict) tea.Cmd {
	return func() tea.Msg {
		sess := app.SyncSession{UserID: userID, Token: serverToken, SymKey: symKey}
		res, err := app.NewSync(st, client, devices, codec).AcceptServer(ctx, sess, c)
		return conflictResolvedMsgFor(c.SyncID, res, err)
	}
}

func conflictResolvedMsgFor(syncID string, res app.ConflictResolution, err error) conflictResolvedMsg {
	if err != nil {
		return conflictResolvedMsg{syncID: syncID, err: err}
	}
	return conflictResolvedMsg{
		syncID:  syncID,
		updated: res.Updated,
		notice:  conflictNoticeText(res.Notice),
	}
}

func conflictNoticeText(notice app.ConflictNotice) string {
	switch notice {
	case app.ConflictNoticeRemoteChanged:
		return "Сервер снова изменил запись — выберите действие ещё раз."
	case app.ConflictNoticeLocalChanged:
		return "Локальная запись изменилась — выберите действие ещё раз."
	case app.ConflictNoticeServerAccepted:
		return "Принята серверная версия."
	default:
		return "Локальная версия сохранена."
	}
}
