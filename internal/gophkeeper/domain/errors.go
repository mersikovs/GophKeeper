package domain

import "errors"

var (
	// ErrUserNotFound возвращается, когда локальный пользователь не найден.
	ErrUserNotFound = errors.New("пользователь не найден")
	// ErrInvalidPassword возвращается при неверном мастер-пароле.
	ErrInvalidPassword = errors.New("invalid password")
	// ErrEntryNotFound возвращается, когда локальная запись не найдена.
	ErrEntryNotFound = errors.New("запись не найдена")
)
