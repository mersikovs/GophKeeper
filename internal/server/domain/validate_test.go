package domain

import (
	"strings"
	"testing"
)

func TestValidID(t *testing.T) {
	tests := []struct {
		name string
		id   string
		want bool
	}{
		{name: "valid characters", id: "abc-123_XYZ", want: true},
		{name: "max length", id: strings.Repeat("a", 128), want: true},
		{name: "empty", id: "", want: false},
		{name: "space", id: " ", want: false},
		{name: "space inside", id: "a b", want: false},
		{name: "slash", id: "id/1", want: false},
		{name: "cyrillic", id: "ид", want: false},
		{name: "over max length", id: strings.Repeat("a", 129), want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidID(tt.id); got != tt.want {
				t.Fatalf("ValidID(%q) = %v, want %v", tt.id, got, tt.want)
			}
		})
	}
}

func TestValidateLogin(t *testing.T) {
	tests := []struct {
		name  string
		login string
		want  bool
	}{
		{name: "empty", login: "", want: false},
		{name: "one char", login: "a", want: false},
		{name: "two chars", login: "ab", want: false},
		{name: "min length", login: "abc", want: true},
		{name: "longer than min", login: "alice", want: true},
		{name: "long login", login: strings.Repeat("a", 64), want: true},
		{name: "cyrillic two chars", login: "ид", want: false},
		{name: "cyrillic three chars", login: "ида", want: true},
		{name: "emoji two chars", login: "🙂🙃", want: false},
		{name: "emoji three chars", login: "🙂🙃😉", want: true},
		{name: "spaces only two chars", login: "  ", want: false},
		{name: "spaces count as chars", login: " a ", want: true},
		{name: "tabs count as chars", login: "\t\ta", want: true},
		{name: "punctuation counts as chars", login: "!@#", want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidateLogin(tt.login); got != tt.want {
				t.Fatalf("ValidateLogin(%q) = %v, want %v", tt.login, got, tt.want)
			}
		})
	}
}
