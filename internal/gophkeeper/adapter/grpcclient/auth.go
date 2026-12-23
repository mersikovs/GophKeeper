package grpcclient

import (
	"context"
	"errors"
	"fmt"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
	pb "github.com/mersikovs/GophKeeper/internal/gophkeeper/proto/gophkeeperv1"
	"github.com/mersikovs/GophKeeper/internal/shared/opaqueconf"
)

var (
	// ErrServerUnavailable — алиас app.ErrServerUnavailable для ошибок недоступности
	// сервера.
	ErrServerUnavailable = app.ErrServerUnavailable
	// ErrServerAuthFailed — алиас app.ErrServerAuthFailed для ошибок аутентификации
	// на сервере.
	ErrServerAuthFailed = app.ErrServerAuthFailed
)

func serverRPCError(err error) error {
	code := status.Code(err)
	if code == codes.Unavailable || code == codes.DeadlineExceeded {
		return fmt.Errorf("%w: %w", ErrServerUnavailable, err)
	}
	return err
}

// Register выполняет регистрацию на сервере по OPAQUE с таймаутом 10 секунд:
// RegistrationInit → RegisterStart → RegistrationFinalize → RegisterFinish.
func (c *Client) Register(ctx context.Context, login, password string) (token string, userID int64, err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	conf := opaqueconf.Configuration()
	oc, err := conf.Client()
	if err != nil {
		return "", 0, err
	}
	regInit, err := oc.RegistrationInit([]byte(password))
	if err != nil {
		return "", 0, err
	}

	startResp, err := c.auth.RegisterStart(ctx, &pb.RegisterStartRequest{
		Login:               login,
		RegistrationRequest: regInit.Serialize(),
	})
	if err != nil {
		if status.Code(err) == codes.AlreadyExists {
			return "", 0, errors.New("логин уже занят на сервере")
		}
		return "", 0, serverRPCError(err)
	}

	regResp, err := oc.Deserialize.RegistrationResponse(startResp.GetRegistrationResponse())
	if err != nil {
		return "", 0, errors.New("сервер вернул некорректный OPAQUE-ответ")
	}
	record, _, err := oc.RegistrationFinalize(regResp, opaqueconf.ClientID(login), opaqueconf.ServerID)
	if err != nil {
		return "", 0, err
	}
	finishResp, err := c.auth.RegisterFinish(ctx, &pb.RegisterFinishRequest{
		Login:              login,
		RegistrationRecord: record.Serialize(),
	})
	if err != nil {
		if status.Code(err) == codes.AlreadyExists {
			return "", 0, errors.New("логин уже занят на сервере")
		}
		return "", 0, serverRPCError(err)
	}
	return finishResp.GetToken(), finishResp.GetUserId(), nil
}

// Login выполняет вход на сервере по OPAQUE с таймаутом 10 секунд:
// GenerateKE1 → LoginStart → GenerateKE3 → LoginFinish. Возвращает токен и userID.
func (c *Client) Login(ctx context.Context, login, password string) (token string, userID int64, err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	conf := opaqueconf.Configuration()
	oc, err := conf.Client()
	if err != nil {
		return "", 0, err
	}
	ke1, err := oc.GenerateKE1([]byte(password))
	if err != nil {
		return "", 0, err
	}

	startResp, err := c.auth.LoginStart(ctx, &pb.LoginStartRequest{
		Login: login,
		Ke1:   ke1.Serialize(),
	})
	if err != nil {
		if status.Code(err) == codes.ResourceExhausted {
			return "", 0, errors.New("слишком много попыток входа, попробуйте позже")
		}
		return "", 0, serverRPCError(err)
	}
	ke2, err := oc.Deserialize.KE2(startResp.GetKe2())
	if err != nil {
		return "", 0, errors.New("сервер вернул некорректный OPAQUE-ответ")
	}
	ke3, _, _, err := oc.GenerateKE3(ke2, opaqueconf.ClientID(login), opaqueconf.ServerID)
	if err != nil {
		return "", 0, ErrServerAuthFailed
	}
	finishResp, err := c.auth.LoginFinish(ctx, &pb.LoginFinishRequest{
		ExchangeId: startResp.GetExchangeId(),
		Ke3:        ke3.Serialize(),
	})
	if err != nil {
		if status.Code(err) == codes.Unauthenticated {
			return "", 0, ErrServerAuthFailed
		}
		if status.Code(err) == codes.ResourceExhausted {
			return "", 0, errors.New("слишком много попыток входа, попробуйте позже")
		}
		return "", 0, serverRPCError(err)
	}
	return finishResp.GetToken(), finishResp.GetUserId(), nil
}

// Logout отзывает текущую серверную сессию по токену с таймаутом 5 секунд.
func (c *Client) Logout(ctx context.Context, token string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ctx = authContext(ctx, token)

	if _, err := c.auth.Logout(ctx, &pb.LogoutRequest{}); err != nil {
		return serverRPCError(err)
	}
	return nil
}

// LogoutAll отзывает все серверные сессии пользователя по токену с таймаутом
// 5 секунд.
func (c *Client) LogoutAll(ctx context.Context, token string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ctx = authContext(ctx, token)

	if _, err := c.auth.LogoutAll(ctx, &pb.LogoutAllRequest{}); err != nil {
		return serverRPCError(err)
	}
	return nil
}
