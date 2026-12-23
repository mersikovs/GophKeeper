package ui

import "testing"

func TestValidateLogin(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "valid", value: "alice"},
		{name: "min length", value: "abc"},
		{name: "empty", value: "", wantErr: true},
		{name: "spaces", value: "   ", wantErr: true},
		{name: "too short", value: "ab", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateLogin(tt.value)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateLogin(%q) error = %v, wantErr %t", tt.value, err, tt.wantErr)
			}
		})
	}
}

func TestValidateTitle(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "valid", value: "my note"},
		{name: "empty", value: "", wantErr: true},
		{name: "spaces", value: " \t ", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateTitle(tt.value)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateTitle(%q) error = %v, wantErr %t", tt.value, err, tt.wantErr)
			}
		})
	}
}

func TestValidatePasswordStrength(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "valid", value: "Abcdef1!"},
		{name: "valid symbol", value: "Abcdef1$"},
		{name: "short", value: "Ab1!", wantErr: true},
		{name: "lowercase only", value: "abcdefgh", wantErr: true},
		{name: "uppercase only", value: "ABCDEFGH", wantErr: true},
		{name: "missing digit", value: "Abcdefg!", wantErr: true},
		{name: "missing special", value: "Abcdefg1", wantErr: true},
		{name: "empty", value: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validatePasswordStrength(tt.value)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validatePasswordStrength(%q) error = %v, wantErr %t", tt.value, err, tt.wantErr)
			}
		})
	}
}

func TestValidatePasswordMatch(t *testing.T) {
	tests := []struct {
		name     string
		password string
		confirm  string
		wantErr  bool
	}{
		{name: "match", password: "secret123", confirm: "secret123"},
		{name: "mismatch", password: "secret123", confirm: "secret124", wantErr: true},
		{name: "empty", password: "", confirm: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			password := tt.password
			err := validatePasswordMatch(&password)(tt.confirm)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validatePasswordMatch(%q, %q) error = %v, wantErr %t", tt.password, tt.confirm, err, tt.wantErr)
			}
		})
	}
}

func TestValidateCardNumber(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "13 digits", value: "1234567890123"},
		{name: "16 digits", value: "4111111111111111"},
		{name: "formatted", value: "4111 1111-1111 1111"},
		{name: "19 digits", value: "1234567890123456789"},
		{name: "too short", value: "123456789012", wantErr: true},
		{name: "too long", value: "12345678901234567890", wantErr: true},
		{name: "too few digits", value: "4111-abcd-efgh", wantErr: true},
		{name: "empty", value: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCardNumber(tt.value)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateCardNumber(%q) error = %v, wantErr %t", tt.value, err, tt.wantErr)
			}
		})
	}
}

func TestValidateCardExpiry(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "valid", value: "12/26"},
		{name: "empty", value: "", wantErr: true},
		{name: "short", value: "1/26", wantErr: true},
		{name: "wrong separator", value: "12-26", wantErr: true},
		{name: "long", value: "12/2026", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCardExpiry(tt.value)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateCardExpiry(%q) error = %v, wantErr %t", tt.value, err, tt.wantErr)
			}
		})
	}
}

func TestValidateCVV(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "3 digits", value: "123"},
		{name: "4 digits", value: "1234"},
		{name: "too short", value: "12", wantErr: true},
		{name: "too long", value: "12345", wantErr: true},
		{name: "non digit", value: "12a", wantErr: true},
		{name: "empty", value: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateCVV(tt.value)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateCVV(%q) error = %v, wantErr %t", tt.value, err, tt.wantErr)
			}
		})
	}
}
