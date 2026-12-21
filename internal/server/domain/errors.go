package domain

import "errors"

var (
	// ErrUserNotFound возвращается, когда пользователь не найден.
	ErrUserNotFound = errors.New("user not found")
	// ErrUserExists возвращается при попытке создать пользователя с занятым логином.
	ErrUserExists = errors.New("user already exists")
	// ErrBlobNotFound возвращается, когда метаданные blob не найдены.
	ErrBlobNotFound = errors.New("blob not found")
	// ErrLoginPendingNotFound возвращается, когда состояние входа не найдено.
	ErrLoginPendingNotFound = errors.New("login pending not found")
	// ErrDeviceRevoked возвращается при обращении с отозванного устройства.
	ErrDeviceRevoked = errors.New("device revoked")
	// ErrDeviceNotFound возвращается, когда устройство не найдено.
	ErrDeviceNotFound = errors.New("device not found")
)
