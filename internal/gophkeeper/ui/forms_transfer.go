package ui

import (
	"fmt"
	"os"
	"path/filepath"

	"charm.land/huh/v2"

	"github.com/mersikovs/GophKeeper/internal/shared/paths"
)

func validateTransferPath(s string) error {
	if paths.ExpandUserPath(s) == "" {
		return fmt.Errorf("путь не может быть пустым")
	}
	return nil
}

func validateExistingFile(s string) error {
	p := paths.ExpandUserPath(s)
	if p == "" {
		return fmt.Errorf("файл не выбран")
	}
	info, err := os.Stat(p)
	if err != nil {
		return fmt.Errorf("файл не найден: %s", p)
	}
	if info.IsDir() {
		return fmt.Errorf("выбран каталог, нужен файл")
	}
	return nil
}

func newFileSelectPicker(key, title, defaultPath string) *huh.FilePicker {
	home, _ := os.UserHomeDir()
	dir := home
	cursor := ""
	if p := paths.ExpandUserPath(defaultPath); p != "" {
		if info, err := os.Stat(filepath.Dir(p)); err == nil && info.IsDir() {
			dir = filepath.Dir(p)
			cursor = filepath.Base(p)
		}
	}
	if driveSwitchSupported() {
		title += " (F2 — сменить диск)"
	}
	var value string
	fp := huh.NewFilePicker().
		Key(key).
		Title(title).
		CurrentDirectory(dir).
		Value(&value).
		Validate(validateExistingFile)
	if cursor != "" {
		fp.Cursor(cursor)
	}
	return fp
}

func newTransferRequestForm(defaultPath string) *huh.Form {
	pathVal := defaultPath
	return newForm(huh.NewGroup(
		huh.NewInput().
			Key("request_path").
			Title("Куда сохранить файл-запрос (.gkreq)").
			Value(&pathVal).
			Validate(validateTransferPath),
	))
}

func newTransferExportForm(defaultRequestPath, defaultOutputPath string) *huh.Form {
	outputVal := defaultOutputPath
	return newForm(huh.NewGroup(
		newFileSelectPicker(
			"request_path",
			"Файл запроса второго устройства (.gkreq)",
			defaultRequestPath,
		),
		huh.NewInput().
			Key("output_path").
			Title("Файл ключа переноса (.gkt)").
			Value(&outputVal).
			Validate(validateTransferPath),
		huh.NewInput().
			Key("password").
			Title("Мастер-пароль").
			EchoMode(huh.EchoModePassword),
	)).WithKeyMap(filePickerKeyMap())
}

func newTransferImportForm(defaultPath string) *huh.Form {
	var password string
	return newForm(huh.NewGroup(
		huh.NewConfirm().
			Key("fingerprint_confirmed").
			Title("Отпечаток этого устройства совпадает с отпечатком, показанным на старом устройстве?").
			Affirmative("Да, совпадает").
			Negative("Нет, отменить").
			Validate(func(v bool) error {
				if !v {
					return fmt.Errorf("нужно подтвердить отпечаток устройства")
				}
				return nil
			}),
		newFileSelectPicker(
			"transfer_path",
			"Файл ключа переноса (.gkt)",
			defaultPath,
		),
		huh.NewInput().
			Key("password").
			Title("Мастер-пароль").
			EchoMode(huh.EchoModePassword).
			Value(&password).
			Validate(validatePasswordStrength),
		huh.NewInput().
			Key("confirm").
			Title("Подтвердите мастер-пароль").
			EchoMode(huh.EchoModePassword).
			Validate(validatePasswordMatch(&password)),
	)).WithKeyMap(filePickerKeyMap())
}
