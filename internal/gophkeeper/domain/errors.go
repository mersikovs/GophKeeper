package domain

import "errors"

var (
	ErrUserNotFound    = errors.New("пользователь не найден")
	ErrInvalidPassword = errors.New("invalid password")
	ErrEntryNotFound   = errors.New("запись не найдена")
)
