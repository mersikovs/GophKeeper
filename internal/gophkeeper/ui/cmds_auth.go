package ui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

type userSavedMsg struct {
	session app.Session
	notice  string
	err     error
}

func saveUserCmd(ctx context.Context, st Store, login, password string, client Remote) tea.Cmd {
	return func() tea.Msg {
		res, err := app.NewAuth(st, client).Register(ctx, login, password)
		if err != nil {
			return userSavedMsg{err: err}
		}
		notice := ""
		if res.ServerUnavailable {
			notice = "Сервер недоступен: аккаунт создан локально, синхронизация будет доступна позже."
		}
		user := &domain.User{ID: res.UserID, Login: res.Login}
		return userSavedMsg{
			session: app.Session{
				User:        user,
				SymKey:      res.SymKey,
				ServerToken: res.ServerToken,
			},
			notice: notice,
		}
	}
}

type loginResultMsg struct {
	session app.Session
	notice  string
	err     error
}

func loginCmd(ctx context.Context, st Store, login, password string, client Remote) tea.Cmd {
	return func() tea.Msg {
		res, err := app.NewAuth(st, client).Login(ctx, login, password)
		if err != nil {
			return loginResultMsg{err: err}
		}
		return loginResultMsg{
			session: app.Session{
				User:        res.User,
				SymKey:      res.SymKey,
				ServerToken: res.ServerToken,
			},
			notice: loginNoticeText(res.Notice, res.NoticeErr),
		}
	}
}

func loginNoticeText(notice app.LoginNotice, detail error) string {
	switch notice {
	case app.LoginNoticeServerUnavailable:
		return "Сервер недоступен: вход локальный."
	case app.LoginNoticeServerPasswordMismatch:
		return "Сервер не принял мастер-пароль: пароль аккаунта на сервере не совпадает с локальным."
	case app.LoginNoticeServerLoginError:
		return "Ошибка входа на сервер: " + detail.Error()
	case app.LoginNoticeAccountBound:
		return "Аккаунт привязан к серверу."
	case app.LoginNoticeAccountBindFailed:
		return "Не удалось привязать аккаунт к серверу: " + detail.Error()
	default:
		return ""
	}
}
