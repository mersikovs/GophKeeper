// Package buildinfo хранит версию, дату и коммит сборки и формирует их строковое
// представление для отображения в UI.
package buildinfo

import (
	"strings"
)

// BuildInfo представляет информацию о сборке
type BuildInfo struct {
	Version string
	Date    string
	Commit  string
}

// NewBuildInfo создает новый BuildInfo из трёх строк
func NewBuildInfo(version, date, commit string) *BuildInfo {
	return &BuildInfo{
		Version: version,
		Date:    date,
		Commit:  commit,
	}
}

// String возвращает строковое представление информации о сборке
func (b *BuildInfo) String() string {
	var parts []string
	if b.Version != "" {
		parts = append(parts, b.Version)
	}
	if b.Date != "" {
		parts = append(parts, b.Date)
	}
	if b.Commit != "" {
		parts = append(parts, b.Commit)
	}
	return strings.Join(parts, " ")
}
