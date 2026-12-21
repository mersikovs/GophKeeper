package buildinfo

import "testing"

func TestNewBuildInfo(t *testing.T) {
	tests := []struct {
		name    string
		version string
		date    string
		commit  string
		want    string
	}{
		{name: "all fields", version: "1.2.3", date: "2026-12-21", commit: "abc123", want: "1.2.3 2026-12-21 abc123"},
		{name: "version only", version: "dev", want: "dev"},
		{name: "date only", date: "2026-12-21", want: "2026-12-21"},
		{name: "commit only", commit: "abc123", want: "abc123"},
		{name: "empty", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NewBuildInfo(tt.version, tt.date, tt.commit)
			if got.Version != tt.version || got.Date != tt.date || got.Commit != tt.commit {
				t.Fatalf("NewBuildInfo() = %+v, want fields %q %q %q", got, tt.version, tt.date, tt.commit)
			}
			if got.String() != tt.want {
				t.Fatalf("String() = %q, want %q", got.String(), tt.want)
			}
		})
	}
}
