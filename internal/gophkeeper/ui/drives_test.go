package ui

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestDriveIndexForPath(t *testing.T) {
	drives := availableDrives()
	if len(drives) == 0 {
		t.Fatal("availableDrives() is empty")
	}

	for i, drive := range drives {
		path := subpathForDrive(drive)
		if got := driveIndexForPath(path); got != i {
			t.Fatalf("driveIndexForPath(%q) = %d, want %d", path, got, i)
		}
	}

	if got := driveIndexForPath(""); got != 0 {
		t.Fatalf("driveIndexForPath(empty) = %d, want 0", got)
	}
	if missing := missingDrive(); missing != "" {
		if got := driveIndexForPath(missing); got != 0 {
			t.Fatalf("driveIndexForPath(%q) = %d, want 0", missing, got)
		}
	}
}

func subpathForDrive(drive string) string {
	if filepath.VolumeName(drive) == "" {
		return filepath.Join(drive, "dir")
	}
	return drive + "dir"
}

func missingDrive() string {
	for c := 'A'; c <= 'Z'; c++ {
		drive := string(c) + `:\`
		volume := filepath.VolumeName(drive)
		if volume == "" {
			continue
		}
		found := false
		for _, available := range availableDrives() {
			if strings.EqualFold(filepath.VolumeName(available), volume) {
				found = true
				break
			}
		}
		if !found {
			return drive
		}
	}
	return ""
}

func TestHomeDriveIndex(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if got, want := homeDriveIndex(), driveIndexForPath(home); got != want {
		t.Fatalf("homeDriveIndex() = %d, want %d", got, want)
	}
}

func TestNextDrive(t *testing.T) {
	drives := availableDrives()
	if len(drives) == 0 {
		t.Fatal("availableDrives() is empty")
	}

	tests := []struct {
		name      string
		current   int
		wantDrive string
		wantIndex int
	}{
		{name: "first", current: 0, wantDrive: drives[1%len(drives)], wantIndex: 1 % len(drives)},
		{name: "last wraps", current: len(drives) - 1, wantDrive: drives[0], wantIndex: 0},
		{name: "negative resets", current: -1, wantDrive: drives[1%len(drives)], wantIndex: 1 % len(drives)},
		{name: "too large resets", current: len(drives), wantDrive: drives[1%len(drives)], wantIndex: 1 % len(drives)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			drive, index, ok := nextDrive(tt.current)
			if !ok || drive != tt.wantDrive || index != tt.wantIndex {
				t.Fatalf("nextDrive(%d) = (%q, %d, %t), want (%q, %d, true)", tt.current, drive, index, ok, tt.wantDrive, tt.wantIndex)
			}
		})
	}
}

func TestFilePickerTitle(t *testing.T) {
	tests := []struct {
		name         string
		drive        string
		wantContains string
	}{
		{name: "empty", drive: "", wantContains: ""},
		{name: "drive", drive: `C:\`, wantContains: `C:\`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			title := filePickerTitle(tt.drive)
			if title == "" {
				t.Fatal("filePickerTitle() is empty")
			}
			if !strings.Contains(title, tt.wantContains) {
				t.Fatalf("filePickerTitle(%q) = %q, want containing %q", tt.drive, title, tt.wantContains)
			}
			if driveSwitchSupported() != strings.Contains(title, "F2") {
				t.Fatalf("filePickerTitle(%q) = %q, driveSwitchSupported=%t", tt.drive, title, driveSwitchSupported())
			}
		})
	}
}
