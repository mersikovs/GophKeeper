package ui

import (
	"fmt"

	"charm.land/huh/v2"
)

func newLoginForm() *huh.Form {
	return newForm(huh.NewGroup(
		huh.NewInput().Key("login").Title("Login").Validate(validateLogin),
		huh.NewInput().Key("password").Title("Password").EchoMode(huh.EchoModePassword),
	))
}

func newRegisterForm() *huh.Form {
	var password string
	return newForm(huh.NewGroup(
		huh.NewInput().Key("login").Title("Login").Validate(validateLogin),
		huh.NewInput().
			Key("password").
			Title("Password").
			EchoMode(huh.EchoModePassword).
			Value(&password).
			Validate(validatePasswordStrength),
		huh.NewInput().
			Key("confirm").
			Title("Подтвердите пароль").
			EchoMode(huh.EchoModePassword).
			Validate(validatePasswordMatch(&password)),
		huh.NewConfirm().
			Key("ack").
			Title("Мастер-пароль не восстанавливается. Ключ хранится в памяти только во время работы приложения.").
			Affirmative("Понимаю").
			Negative("Отмена").
			Validate(func(v bool) error {
				if !v {
					return fmt.Errorf("нужно подтвердить условие")
				}
				return nil
			}),
	))
}
