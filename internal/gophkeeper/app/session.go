package app

import "github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"

// Session хранит данные и секреты текущего пользователя.
type Session struct {
	User        *domain.User
	SymKey      []byte
	ServerToken string
}

// Wipe затирает байты symKey в исходном срезе и сбрасывает ссылки на секреты
// сессии.
//
// clear(s.SymKey) обнуляет общий массив, поэтому копии среза, указывающие на
// тот же массив, тоже увидят нули. Копии с отдельным массивом Wipe не
// затрагивает. ServerToken и User сбрасываются, чтобы сессия больше не хранила
// данные пользователя.
//
// Попытка ускорить затирание данных, но после выполнения копии все равно могут остаться
// Покане сработает GC
//
// Используется при выходе, автоблокировке и перед заменой сессии новой.
func (s *Session) Wipe() {
	clear(s.SymKey)
	s.SymKey = nil
	s.ServerToken = ""
	s.User = nil
}
