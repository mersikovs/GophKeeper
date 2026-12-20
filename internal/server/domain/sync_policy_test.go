package domain

import "testing"

func TestDecidePush(t *testing.T) {
	tests := []struct {
		name           string
		base, current  int64
		wantAccepted   bool
		wantNewVersion int64
	}{
		{name: "insert", base: 0, current: 0, wantAccepted: true, wantNewVersion: 1},
		{name: "update", base: 3, current: 3, wantAccepted: true, wantNewVersion: 4},
		{name: "stale for existing", base: 2, current: 3, wantAccepted: false, wantNewVersion: 3},
		{name: "stale for missing", base: 2, current: 0, wantAccepted: false, wantNewVersion: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			accepted, newVersion := DecidePush(tt.base, tt.current)
			if accepted != tt.wantAccepted || newVersion != tt.wantNewVersion {
				t.Fatalf("DecidePush(%d, %d) = (%v, %d), want (%v, %d)",
					tt.base, tt.current, accepted, newVersion, tt.wantAccepted, tt.wantNewVersion)
			}
		})
	}
}
