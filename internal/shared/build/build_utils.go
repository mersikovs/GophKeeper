package build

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

// BuildString возвращает объединённую строку из трёх входных параметров
func BuildString(version, date, commit string) string {
	if version == "" {
		version = "N/A"
	}
	if date == "" {
		date = "N/A"
	}
	if commit == "" {
		commit = "N/A"
	}
	return strings.Join([]string{version, date, commit}, " ")
}
