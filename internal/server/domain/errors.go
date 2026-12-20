package domain

import "errors"

var (
	ErrUserNotFound         = errors.New("user not found")
	ErrUserExists           = errors.New("user already exists")
	ErrBlobNotFound         = errors.New("blob not found")
	ErrLoginPendingNotFound = errors.New("login pending not found")
	ErrDeviceRevoked        = errors.New("device revoked")
	ErrDeviceNotFound       = errors.New("device not found")
)
