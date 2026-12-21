package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/bytemare/opaque"

	"github.com/mersikovs/GophKeeper/internal/server/auth"
	"github.com/mersikovs/GophKeeper/internal/server/domain"
	"github.com/mersikovs/GophKeeper/internal/shared/opaqueconf"
)

const pendingLoginTTL = 5 * time.Minute

// AuthStore — порт хранилища, нужный аутентификации
type AuthStore interface {
	SessionStore
	GetUserByLogin(ctx context.Context, login string) (*domain.User, error)
	CreateUser(ctx context.Context, login string, opaqueRecord []byte) (int64, error)
	CreateLoginPending(ctx context.Context, p domain.LoginPending) error
	GetLoginPending(ctx context.Context, exchangeID string) (*domain.LoginPending, error)
	DeleteLoginPending(ctx context.Context, exchangeID string) error
	CountLoginPending(ctx context.Context, login, clientIP string, now time.Time) (byLogin, byIP int64, err error)
	DeleteExpiredLoginPending(ctx context.Context, now time.Time) (int64, error)
}

// Auth — прикладной сервис аутентификации
type Auth struct {
	store   AuthStore
	ttl     time.Duration
	conf    *opaque.Configuration
	server  *opaque.Server
	now     func() time.Time
	limiter *loginLimiter
}

// NewAuth создаёт Auth с OPAQUE-сервером на переданном ключевом материале и
// заданным TTL сессий.
func NewAuth(st AuthStore, ttl time.Duration, skm *opaque.ServerKeyMaterial) (*Auth, error) {
	conf := opaqueconf.Configuration()
	srv, err := conf.Server()
	if err != nil {
		return nil, err
	}
	if err := srv.SetKeyMaterial(skm); err != nil {
		return nil, err
	}
	return &Auth{store: st, ttl: ttl, conf: conf, server: srv, now: time.Now, limiter: newLoginLimiter()}, nil
}

// RegisterStart обрабатывает первый шаг регистрации по протоколу OPAQUE.
//
// Логин обрезается по краям и проверяется через ValidateLogin, затем проверяется,
// что пользователь с таким логином ещё не создан. Запрос клиента
// десериализуется, для него формируется ответ сервера OPAQUE с credential ID из
// логина. На этом шаге пользователь в базе ещё н е создаётся.
func (a *Auth) RegisterStart(ctx context.Context, login string, registrationRequest []byte) ([]byte, error) {
	login = strings.TrimSpace(login)
	if !domain.ValidateLogin(login) {
		return nil, invalidArgument("логин должен быть не короче 3 символов")
	}
	if _, err := a.store.GetUserByLogin(ctx, login); err == nil {
		return nil, alreadyExists("user already exists")
	} else if !errors.Is(err, domain.ErrUserNotFound) {
		return nil, internal("не удалось проверить пользователя", err)
	}

	request, err := a.server.Deserialize.RegistrationRequest(registrationRequest)
	if err != nil {
		return nil, invalidArgument("некорректный запрос регистрации")
	}
	response, err := a.server.RegistrationResponse(request, opaqueconf.CredentialID(login), nil)
	if err != nil {
		return nil, internal("не удалось обработать запрос регистрации", err)
	}
	return response.Serialize(), nil
}

// RegisterFinish завершает регистрацию по OPAQUE и выдаёт сессию.
//
// Логин обрезается по краям и проверяется через ValidateLogin. Запись
// регистрации клиента десериализуется, затем CreateUser сохраняет пользователя
// с OPAQUE-записью. После успешного создания выпускается сессия через
// issueSession. Если пользователь с таким логином уже появился, возвращается
// AlreadyExists.
func (a *Auth) RegisterFinish(ctx context.Context, login string, registrationRecord []byte) (Session, error) {
	login = strings.TrimSpace(login)
	if !domain.ValidateLogin(login) {
		return Session{}, invalidArgument("логин должен быть не короче 3 символов")
	}
	record, err := a.server.Deserialize.RegistrationRecord(registrationRecord)
	if err != nil {
		return Session{}, invalidArgument("некорректная запись регистрации")
	}
	userID, err := a.store.CreateUser(ctx, login, record.Serialize())
	if errors.Is(err, domain.ErrUserExists) {
		return Session{}, alreadyExists("user already exists")
	}
	if err != nil {
		return Session{}, internal("не удалось создать пользователя", err)
	}
	return a.issueSession(ctx, userID)
}

// LoginStart обрабатывает первый шаг входа по OPAQUE.
//
// Обрезает логин, проверяет лимит попыток через a.limiter и количество
// незавершённых входов (maxPendingPerLogin/maxPendingPerIP), разбирает KE1
// клиента. Если пользователь найден, используется его OPAQUE-запись; иначе —
// фиктивная запись для того же credential ID, чтобы не раскрывать существование
// логина. Сервер формирует KE2, создаёт случайный exchangeID и сохраняет
// LoginPending с MAC и секретом сессии до истечения pendingLoginTTL.
//
// Возвращает exchangeID и сериализованный KE2. Ошибки валидации —
// InvalidArgument, превышение лимитов — ResourceExhausted, сбои OPAQUE, rand и
// хранилища — Internal. Используется в gRPC-методе AuthService.LoginStart.
func (a *Auth) LoginStart(ctx context.Context, login string, ke1Raw []byte, clientIP string) (string, []byte, error) {
	login = strings.TrimSpace(login)
	if login == "" {
		return "", nil, invalidArgument("не указан логин")
	}
	now := a.now()
	if !a.limiter.allow(login, clientIP, now) {
		return "", nil, resourceExhausted("too many login attempts, try again later")
	}
	ke1, err := a.server.Deserialize.KE1(ke1Raw)
	if err != nil {
		return "", nil, invalidArgument("некорректный запрос входа")
	}
	byLogin, byIP, err := a.store.CountLoginPending(ctx, login, clientIP, now)
	if err != nil {
		return "", nil, internal("не удалось проверить состояние входа", err)
	}
	if byLogin >= maxPendingPerLogin || (clientIP != "" && byIP >= maxPendingPerIP) {
		return "", nil, resourceExhausted("too many pending login attempts, try again later")
	}

	var userID int64
	user, err := a.store.GetUserByLogin(ctx, login)
	var clientRecord *opaque.ClientRecord
	if err == nil && len(user.OpaqueRecord) > 0 {
		record, derr := a.server.Deserialize.RegistrationRecord(user.OpaqueRecord)
		if derr != nil {
			return "", nil, internal("не удалось загрузить запись пользователя", derr)
		}
		clientRecord = &opaque.ClientRecord{
			CredentialIdentifier: opaqueconf.CredentialID(login),
			ClientIdentity:       opaqueconf.ClientID(login),
			RegistrationRecord:   record,
		}
		userID = user.ID
	} else {
		fake, ferr := a.conf.GetFakeRecord(opaqueconf.CredentialID(login))
		if ferr != nil {
			return "", nil, internal("не удалось подготовить вход", ferr)
		}
		clientRecord = fake
		userID = 0
	}

	ke2, serverOutput, err := a.server.GenerateKE2(ke1, clientRecord)
	if err != nil {
		return "", nil, internal("не удалось обработать вход", err)
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, internal("не удалось создать идентификатор обмена", err)
	}
	exchangeID := hex.EncodeToString(raw)
	if err := a.store.CreateLoginPending(ctx, domain.LoginPending{
		ExchangeID:    exchangeID,
		Login:         login,
		ClientIP:      clientIP,
		UserID:        userID,
		ClientMAC:     serverOutput.ClientMAC,
		SessionSecret: serverOutput.SessionSecret,
		ExpiresAt:     now.Add(pendingLoginTTL),
	}); err != nil {
		return "", nil, internal("не удалось сохранить состояние входа", err)
	}
	return exchangeID, ke2.Serialize(), nil
}

// LoginFinish завершает вход по OPAQUE и выдаёт сессию.
//
// Проверяет exchange_id и лимит завершений через a.limiter, загружает
// LoginPending и пытается сразу удалить его. Если запись не найдена или
// просрочена либо UserID == 0 (вход для несуществующего логина), возвращается
// Unauthenticated. Неудачные попытки отмечаются в limiter через fail, успешная —
// через succeed. После проверки KE3 через server.LoginFinish выпускается сессия
// через issueSession.
//
// Ошибки хранилища и выпуска сессии возвращаются как Internal, превышение
// лимита — как ResourceExhausted.
func (a *Auth) LoginFinish(ctx context.Context, exchangeID string, ke3Raw []byte, clientIP string) (Session, error) {
	exchangeID = strings.TrimSpace(exchangeID)
	if exchangeID == "" {
		return Session{}, invalidArgument("не указан exchange_id")
	}
	now := a.now()
	if !a.limiter.allowFinish(clientIP, now) {
		return Session{}, resourceExhausted("too many login attempts, try again later")
	}
	pending, err := a.store.GetLoginPending(ctx, exchangeID)
	if err != nil {
		if errors.Is(err, domain.ErrLoginPendingNotFound) {
			a.limiter.fail("", clientIP, now)
			return Session{}, unauthenticated("invalid or expired login", err)
		}
		return Session{}, internal("не удалось загрузить состояние входа", err)
	}
	_ = a.store.DeleteLoginPending(ctx, exchangeID)

	login := pending.Login
	ip := pending.ClientIP
	if ip == "" {
		ip = clientIP
	}
	if pending.UserID == 0 || !pending.ExpiresAt.After(now) {
		if pending.UserID == 0 {
			a.limiter.fail(login, ip, now)
		}
		return Session{}, unauthenticated("invalid login or password", nil)
	}
	ke3, err := a.server.Deserialize.KE3(ke3Raw)
	if err != nil {
		a.limiter.fail(login, ip, now)
		return Session{}, unauthenticated("invalid login or password", err)
	}
	if err := a.server.LoginFinish(ke3, pending.ClientMAC); err != nil {
		a.limiter.fail(login, ip, now)
		return Session{}, unauthenticated("invalid login or password", err)
	}
	a.limiter.succeed(login)
	return a.issueSession(ctx, pending.UserID)
}

// Logout удаляет сессию по токену.
//
// Токен обрезается по краям; пустой токен возвращает Unauthenticated. В
// хранилище передаётся SHA-256-хеш токена через serverauth.HashToken — сам
// токен не хранится. Ошибка удаления возвращается как Internal.
func (a *Auth) Logout(ctx context.Context, token string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return unauthenticated("missing token", nil)
	}
	if err := a.store.DeleteSession(ctx, auth.HashToken(token)); err != nil {
		return internal("failed to delete session", err)
	}
	return nil
}

// LogoutAll удаляет все сессии пользователя.
func (a *Auth) LogoutAll(ctx context.Context, userID int64) error {
	if err := a.store.DeleteSessionsByUser(ctx, userID); err != nil {
		return internal("failed to delete sessions", err)
	}
	return nil
}

// CleanupExpiredPending удаляет просроченные записи LoginPending и возвращает
// количество удалённых.
func (a *Auth) CleanupExpiredPending(ctx context.Context) (int64, error) {
	n, err := a.store.DeleteExpiredLoginPending(ctx, a.now())
	if err != nil {
		return 0, internal("failed to clean up expired login attempts", err)
	}
	return n, nil
}

func (a *Auth) issueSession(ctx context.Context, userID int64) (Session, error) {
	expiresAt := a.now().Add(a.ttl)
	token, err := IssueSession(ctx, a.store, userID, expiresAt)
	if err != nil {
		return Session{}, internal("не удалось создать сессию", err)
	}
	return Session{Token: token, UserID: userID}, nil
}
