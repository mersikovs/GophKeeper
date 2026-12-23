package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"time"

	"github.com/mersikovs/GophKeeper/internal/server/auth"
)

// SessionStore — порт хранилища сессий: создание, удаление одной сессии и всех
// сессий пользователя.
type SessionStore interface {
	CreateSession(ctx context.Context, userID int64, tokenHash []byte, expiresAt time.Time) error
	DeleteSession(ctx context.Context, tokenHash []byte) error
	DeleteSessionsByUser(ctx context.Context, userID int64) error
}

// Session — выданная сервером сессия пользователя.
type Session struct {
	// Token — исходный непрозрачный токен
	Token string
	// UserID — владелец сессии.
	UserID int64
}

// IssueSession создаёт случайный токен сессии, сохраняет в хранилище
// его SHA-256-хеш с переданным сроком действия expiresAt и возвращает
// исходный токен.
//
// В хранилище попадает только хеш: по базе нельзя восстановить действующий токен.
// При ошибке генерации токена или сохранения сессии возвращается пустой токен и исходная
// ошибка. Функция не обращается к системным часам: срок действия сессии
// вычисляет вызывающий код.
//
// Используется после успешной регистрации или входа. Клиент
// получает токен в ответе и передаёт его в заголовке Authorization как Bearer;
// сервер ищет сессию по SHA-256-хешу через auth.HashToken.
func IssueSession(ctx context.Context, st SessionStore, userID int64, expiresAt time.Time) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	if err := st.CreateSession(ctx, userID, auth.HashToken(token), expiresAt); err != nil {
		return "", err
	}
	return token, nil
}
