package app

import "github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"

// SyncStatus — сводка состояния синхронизации для отображения в UI
type SyncStatus struct {
	LocalActive  int64
	LocalClean   int64
	PendingPush  int64
	ServerActive int64
	PendingPull  int64
	Percent      int
}

// CalculateSyncStatus вычисляет SyncStatus по локальной статистике и данным
// сервера.
func CalculateSyncStatus(local domain.LocalSyncStats, serverActive, pendingPull int64) SyncStatus {
	percent := 0
	if local.Dirty == 0 && pendingPull == 0 {
		percent = 100
	} else {
		denom := max(local.Active, serverActive)
		if denom > 0 {
			percent = int(local.Clean * 100 / denom)
		}
	}
	if percent < 0 {
		percent = 0
	}
	if percent > 100 {
		percent = 100
	}
	return SyncStatus{
		LocalActive:  local.Active,
		LocalClean:   local.Clean,
		PendingPush:  local.Dirty,
		ServerActive: serverActive,
		PendingPull:  pendingPull,
		Percent:      percent,
	}
}
