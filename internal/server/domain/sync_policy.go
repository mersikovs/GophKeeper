package domain

// DecidePush проверяет, можно ли принять изменение с базовой версией baseVersion
// поверх текущей версии currentVersion, и возвращает признак принятия и новую версию.
//
// Изменение принимается только при совпадении версий:
// в этом случае новая версия равна currentVersion+1. Если baseVersion не совпадает
// с currentVersion, изменение отклоняется, а newVersion возвращается равной
// currentVersion — это позволяет вызывающему коду узнать актуальную версию.
// Используется для выявления конфликтов когда клиент отправляет версию,
// а на сервере она может быть обновлена уже
func DecidePush(baseVersion, currentVersion int64) (accepted bool, newVersion int64) {
	if baseVersion != currentVersion {
		return false, currentVersion
	}
	return true, currentVersion + 1
}
