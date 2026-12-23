//go:build !windows

package ui

func systemDrives() []string {
	return []string{"/"}
}

func driveSwitchSupported() bool {
	return false
}
