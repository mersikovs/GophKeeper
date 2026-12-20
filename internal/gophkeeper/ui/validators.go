package ui

import (
	"fmt"
	"strings"
	"unicode"
)

func validateLogin(s string) error {
	if strings.TrimSpace(s) == "" {
		return fmt.Errorf("логин не может быть пустым")
	}
	if len(s) < 3 {
		return fmt.Errorf("логин должен быть не короче 3 символов")
	}
	return nil
}

func validateTitle(s string) error {
	if strings.TrimSpace(s) == "" {
		return fmt.Errorf("заголовок не может быть пустым")
	}
	return nil
}

func validatePasswordStrength(s string) error {
	var hasUpper, hasLower, hasDigit, hasSpecial bool
	for _, r := range s {
		switch {
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsLower(r):
			hasLower = true
		case unicode.IsDigit(r):
			hasDigit = true
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			hasSpecial = true
		}
	}

	var missing []string
	if len(s) < 8 {
		missing = append(missing, "не менее 8 символов")
	}
	if !hasUpper {
		missing = append(missing, "заглавная буква")
	}
	if !hasLower {
		missing = append(missing, "строчная буква")
	}
	if !hasDigit {
		missing = append(missing, "цифра")
	}
	if !hasSpecial {
		missing = append(missing, "специальный символ")
	}
	if len(missing) > 0 {
		return fmt.Errorf("пароль должен содержать: %s", strings.Join(missing, ", "))
	}
	return nil
}

func validatePasswordMatch(password *string) func(string) error {
	return func(s string) error {
		if s != *password {
			return fmt.Errorf("пароли не совпадают")
		}
		return nil
	}
}

func validateCardNumber(s string) error {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	if len(digits) < 13 || len(digits) > 19 {
		return fmt.Errorf("номер карты: 13–19 цифр")
	}
	return nil
}

func validateCardExpiry(s string) error {
	if len(s) != 5 || s[2] != '/' {
		return fmt.Errorf("формат MM/YY")
	}
	return nil
}

func validateCVV(s string) error {
	if len(s) < 3 || len(s) > 4 {
		return fmt.Errorf("CVV: 3–4 цифры")
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return fmt.Errorf("CVV: только цифры")
		}
	}
	return nil
}
