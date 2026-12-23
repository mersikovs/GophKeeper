package domain

import "unicode/utf8"

// MinLoginLen — минимальная длина логина в символах (рунах)
const MinLoginLen = 3

// ValidID проверяет, что идентификатор не пустой, не длиннее 128 символов
// и состоит только из ASCII-букв, цифр, дефиса и подчёркивания.
//
// Пробелы и другие символы считаются недопустимыми: функция не обрезает строку
// и не нормализует её. Используется перед загрузкой и чтением файла
func ValidID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

// ValidateLogin проверяет, что логин содержит не менее трёх символов (рун).
//
// Функция не обрезает пробелы и не проверяет допустимые символы: вызывающий код
// должен передать уже нормализованный логин. Используется при регистрации.
func ValidateLogin(login string) bool {
	return utf8.RuneCountInString(login) >= MinLoginLen
}
