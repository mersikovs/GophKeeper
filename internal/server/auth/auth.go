// Package auth хранит идентификатор аутентифицированного пользователя в
// контексте запроса и хеширует токены сессий.
package auth

import (
	"context"
	"crypto/sha256"
)

type contextKey struct{}

// WithUserID возвращает копию контекста с идентификатором пользователя.
// Используется gRPC-интерцептором после успешной проверки сессии.
func WithUserID(ctx context.Context, userID int64) context.Context {
	return context.WithValue(ctx, contextKey{}, userID)
}

// UserID извлекает идентификатор пользователя, сохранённый через WithUserID.
// Второй результат равен false, если идентификатора в контексте нет.
func UserID(ctx context.Context) (int64, bool) {
	id, ok := ctx.Value(contextKey{}).(int64)
	return id, ok
}

// HashToken возвращает SHA-256-хеш токена сессии в виде среза байт.
//
// В базе хранятся только хеши токенов. Используется в gRPC-интерцепторе
// авторизации, при выпуске сессии и выходе.
func HashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
