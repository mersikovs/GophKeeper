package app

import (
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

func TestCalculateSyncStatus(t *testing.T) {
	tests := []struct {
		name            string
		local           domain.LocalSyncStats
		serverActive    int64
		pendingPull     int64
		wantPercent     int
		wantPendingPush int64
	}{
		{
			name:            "everything synced",
			local:           domain.LocalSyncStats{Active: 10, Clean: 10},
			serverActive:    10,
			pendingPull:     0,
			wantPercent:     100,
			wantPendingPush: 0,
		},
		{
			name:            "local dirty entries use local active",
			local:           domain.LocalSyncStats{Active: 10, Clean: 5, Dirty: 2},
			serverActive:    3,
			pendingPull:     0,
			wantPercent:     50,
			wantPendingPush: 2,
		},
		{
			name:            "server active is larger denominator",
			local:           domain.LocalSyncStats{Active: 4, Clean: 2, Dirty: 1},
			serverActive:    8,
			pendingPull:     0,
			wantPercent:     25,
			wantPendingPush: 1,
		},
		{
			name:            "pending pull with empty local",
			local:           domain.LocalSyncStats{},
			serverActive:    10,
			pendingPull:     2,
			wantPercent:     0,
			wantPendingPush: 0,
		},
		{
			name:            "zero denominator",
			local:           domain.LocalSyncStats{Dirty: 1},
			serverActive:    0,
			pendingPull:     0,
			wantPercent:     0,
			wantPendingPush: 1,
		},
		{
			name:            "clamped to 100",
			local:           domain.LocalSyncStats{Active: 1, Clean: 2},
			serverActive:    0,
			pendingPull:     1,
			wantPercent:     100,
			wantPendingPush: 0,
		},
		{
			name:            "clamped to 0",
			local:           domain.LocalSyncStats{Active: 5, Clean: -1},
			serverActive:    0,
			pendingPull:     1,
			wantPercent:     0,
			wantPendingPush: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CalculateSyncStatus(tt.local, tt.serverActive, tt.pendingPull)
			if got.Percent != tt.wantPercent {
				t.Fatalf("Percent = %d, want %d", got.Percent, tt.wantPercent)
			}
			if got.PendingPush != tt.wantPendingPush {
				t.Fatalf("PendingPush = %d, want %d", got.PendingPush, tt.wantPendingPush)
			}
			if got.LocalActive != tt.local.Active || got.LocalClean != tt.local.Clean ||
				got.ServerActive != tt.serverActive || got.PendingPull != tt.pendingPull {
				t.Fatalf("unexpected status fields: %+v", got)
			}
		})
	}
}
