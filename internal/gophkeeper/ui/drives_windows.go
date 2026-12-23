//go:build windows

package ui

import (
	"fmt"

	"golang.org/x/sys/windows"
)

func driveSwitchSupported() bool {
	return true
}

func systemDrives() []string {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	drives := make([]string, 0, 26)
	for i := range 26 {
		if mask&(1<<uint(i)) != 0 {
			drives = append(drives, fmt.Sprintf("%c:\\", 'A'+i))
		}
	}
	return drives
}
