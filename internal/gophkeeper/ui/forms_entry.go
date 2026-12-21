package ui

import (
	"fmt"
	"os"
	"strconv"

	"charm.land/huh/v2"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

func newEntryForm(kind, title, value, login, password, cardNumber, cardExpiry, cardCVV, cardHolder, filePath string, metaCount int) *huh.Form {
	if kind == "" {
		kind = domain.KindText
	}
	kindVal := kind
	titleVal := title
	valueVal := value
	loginVal := login
	passwordVal := password

	cardNumberVal := cardNumber
	cardExpiryVal := cardExpiry
	cardCVVVal := cardCVV
	cardHolderVal := cardHolder
	filePathVal := filePath

	countVal := strconv.Itoa(metaCount)

	home, _ := os.UserHomeDir()

	form := newForm(
		huh.NewGroup(
			huh.NewSelect[string]().Key("kind").Title("Тип").Options(
				huh.NewOption("Текст", domain.KindText),
				huh.NewOption("Логин/Пароль", domain.KindCredentials),
				huh.NewOption("Карта", domain.KindCard),
				huh.NewOption("Файл", domain.KindFile),
			).Value(&kindVal),
			huh.NewInput().Key("title").Title("Заголовок").Value(&titleVal).Validate(validateTitle),
		),
		huh.NewGroup(
			huh.NewText().
				Key("value").
				Title("Текст").
				Value(&valueVal).
				Lines(5), // начальная высота, опционально
		).WithHideFunc(func() bool { return kindVal != domain.KindText }),
		huh.NewGroup(
			huh.NewInput().Key("login").Title("Логин").Value(&loginVal),
			huh.NewInput().Key("password").Title("Пароль").EchoMode(huh.EchoModePassword).Value(&passwordVal),
		).WithHideFunc(func() bool { return kindVal != domain.KindCredentials }),
		huh.NewGroup(
			huh.NewInput().Key("card_number").Title("Номер карты").Value(&cardNumberVal).
				Validate(validateCardNumber),
			huh.NewInput().Key("card_expiry").Title("Срок (MM/YY)").Value(&cardExpiryVal).
				Validate(validateCardExpiry),
			huh.NewInput().Key("card_cvv").Title("CVV").EchoMode(huh.EchoModePassword).Value(&cardCVVVal).
				Validate(validateCVV),
			huh.NewInput().Key("card_holder").Title("Держатель").Value(&cardHolderVal),
		).WithHideFunc(func() bool { return kindVal != domain.KindCard }),
		huh.NewGroup(
			huh.NewFilePicker().
				Key("file_path").
				Title(filePickerTitle("")).
				CurrentDirectory(home).
				Value(&filePathVal),
		).WithHideFunc(func() bool { return kindVal != domain.KindFile }),
		huh.NewGroup(
			huh.NewInput().Key("meta_count").Title("Сколько полей метаданных (0-5)").Value(&countVal).
				Validate(func(s string) error {
					n, err := strconv.Atoi(s)
					if err != nil || n < 0 || n > 5 {
						return fmt.Errorf("введите число от 0 до 5")
					}
					return nil
				}),
		),
	)

	form.WithKeyMap(filePickerKeyMap())
	return form
}
