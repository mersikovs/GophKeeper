package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log/slog"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

// RegisterResult — результат регистрации клиента
type RegisterResult struct {
	UserID            int64
	Login             string
	SymKey            []byte
	ServerToken       string
	ServerUnavailable bool
}

// LoginNotice — предупреждение о серверной части входа: сервер недоступен,
// отклонил пароль, произошла ошибка входа, аккаунт привязан или ошибка привязки.
type LoginNotice int

const (
	// LoginNoticeNone — предупреждений нет.
	LoginNoticeNone LoginNotice = iota
	// LoginNoticeServerUnavailable — сервер недоступен, вход выполнен локально.
	LoginNoticeServerUnavailable
	// LoginNoticeServerPasswordMismatch — сервер отклонил пароль.
	LoginNoticeServerPasswordMismatch
	// LoginNoticeServerLoginError — прочая ошибка входа на сервере.
	LoginNoticeServerLoginError
	// LoginNoticeAccountBound — локальный аккаунт успешно привязан к серверу.
	LoginNoticeAccountBound
	// LoginNoticeAccountBindFailed — не удалось привязать аккаунт к серверу.
	LoginNoticeAccountBindFailed
)

// LoginResult — результат входа: пользователь, его symKey, серверный токен и
// предупреждение Notice с возможной причиной NoticeErr.
type LoginResult struct {
	User        *domain.User
	SymKey      []byte
	ServerToken string
	Notice      LoginNotice
	NoticeErr   error
}

// Auth — для клиентской аудентификации
type Auth struct {
	users  UserRepo
	server ServerAuth
}

// NewAuth создаёт Auth с репозиторием пользователей и серверным портом.
func NewAuth(users UserRepo, server ServerAuth) *Auth {
	return &Auth{users: users, server: server}
}

// Register регистрирует нового локального пользователя и по возможности
// привязывает его к серверу.
//
// Проверяет, что логин ещё не занят локально (на клиенте вряд ли гонка), генерирует случайный symKey,
// защищает его паролем через ProtectSymKey и сохраняет соль и защищённый ключ
// в локальной базе. Если сервер доступен, пользователь регистрируется и на нём,
// а ServerUserID сохраняется локально. При ErrServerUnavailable аккаунт
// создаётся только локально с ServerUnavailable = true; остальные ошибки сервера
// прерывают регистрацию.
func (a *Auth) Register(ctx context.Context, login, password string) (RegisterResult, error) {
	users, err := a.users.ListUsers(ctx)
	if err != nil {
		return RegisterResult{}, err
	}
	for _, u := range users {
		if u.Login == login {
			return RegisterResult{}, errors.New("пользователь с таким логином уже существует")
		}
	}

	symKey := make([]byte, 32)
	if _, err := rand.Read(symKey); err != nil {
		return RegisterResult{}, err
	}
	salt, protectedSymKey, err := ProtectSymKey(password, symKey)
	if err != nil {
		return RegisterResult{}, err
	}

	var serverToken string
	var serverUserID int64
	var serverUnavailable bool
	if token, uid, serr := a.server.Register(ctx, login, password); serr != nil {
		if errors.Is(serr, ErrServerUnavailable) {
			serverUnavailable = true
		} else {
			return RegisterResult{}, serr
		}
	} else {
		serverToken = token
		serverUserID = uid
	}

	id, err := a.users.CreateUser(ctx,
		login,
		base64.StdEncoding.EncodeToString(salt),
		base64.StdEncoding.EncodeToString(protectedSymKey),
	)
	if err != nil {
		return RegisterResult{}, err
	}
	if serverUserID != 0 {
		if err := a.users.SetServerUserID(ctx, id, serverUserID); err != nil {
			slog.Warn("set server user id failed", "err", err)
		}
	}
	return RegisterResult{
		UserID:            id,
		Login:             login,
		SymKey:            symKey,
		ServerToken:       serverToken,
		ServerUnavailable: serverUnavailable,
	}, nil
}

// Login проверяет мастер-пароль локально и по возможности получает серверный
// токен.
//
// Находит пользователя по логину, расшифровывает symKey через UnlockSymKey и
// возвращает его вместе с пользователем. Если аккаунт уже привязан к серверу,
// выполняется server.Login; при недоступнсти сервера или ошибке входа
// возвращается соответствующий Notice, но локальный вход не отменяется. Если
// аккаунт ещё не привязан, выполняется server.Register, а при успехе сохраняется
// ServerUserID (ошибка сохранения только логируется).
func (a *Auth) Login(ctx context.Context, login, password string) (LoginResult, error) {
	u, err := a.users.GetUserByLogin(ctx, login)
	if err != nil {
		return LoginResult{}, err
	}
	symKey, err := UnlockSymKey(password, u.KDFSalt, u.ProtectedSymKey)
	if err != nil {
		return LoginResult{}, err
	}

	var token string
	var notice LoginNotice
	var noticeErr error
	if u.ServerUserID != 0 {
		newToken, _, serr := a.server.Login(ctx, login, password)
		switch {
		case serr == nil:
			token = newToken
		case errors.Is(serr, ErrServerUnavailable):
			notice = LoginNoticeServerUnavailable
		case errors.Is(serr, ErrServerAuthFailed):
			notice = LoginNoticeServerPasswordMismatch
		default:
			notice = LoginNoticeServerLoginError
			noticeErr = serr
		}
	} else {
		newToken, uid, serr := a.server.Register(ctx, login, password)
		switch {
		case serr == nil:
			u.ServerUserID = uid
			token = newToken
			if err := a.users.SetServerUserID(ctx, u.ID, uid); err != nil {
				slog.Warn("set server user id failed", "err", err)
			}
			notice = LoginNoticeAccountBound
		case errors.Is(serr, ErrServerUnavailable):
			notice = LoginNoticeServerUnavailable
		default:
			notice = LoginNoticeAccountBindFailed
			noticeErr = serr
		}
	}

	return LoginResult{
		User:        u,
		SymKey:      symKey,
		ServerToken: token,
		Notice:      notice,
		NoticeErr:   noticeErr,
	}, nil
}
