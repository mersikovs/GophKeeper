package auth

import (
	"context"
	"crypto/sha256"
)

type contextKey struct{}

func WithUserID(ctx context.Context, userID int64) context.Context {
	return context.WithValue(ctx, contextKey{}, userID)
}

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
