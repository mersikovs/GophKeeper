package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func availableDrives() []string {
	return systemDrives()
}

func driveIndexForPath(path string) int {
	drives := availableDrives()
	if len(drives) == 0 {
		return 0
	}
	volume := filepath.VolumeName(path)
	for i, drive := range drives {
		if strings.EqualFold(filepath.VolumeName(drive), volume) {
			return i
		}
	}
	return 0
}

func homeDriveIndex() int {
	home, err := os.UserHomeDir()
	if err != nil {
		return 0
	}
	return driveIndexForPath(home)
}

func nextDrive(current int) (string, int, bool) {
	drives := availableDrives()
	if len(drives) == 0 {
		return "", 0, false
	}
	if current < 0 || current >= len(drives) {
		current = 0
	}
	next := (current + 1) % len(drives)
	return drives[next], next, true
}

func filePickerTitle(drive string) string {
	title := "Выберите файл"
	if drive != "" {
		title = fmt.Sprintf("Выберите файл: %s", drive)
	}
	if driveSwitchSupported() {
		title += " (F2 — сменить диск)"
	}
	return title
}
