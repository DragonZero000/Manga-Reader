package screens

import (
	"os"
	"testing"

	"mangareader/internal/i18n"
)

// quiet отключает фоновое применение обложек в тестах, где они не
// проверяются: готовые миниатюры не трогают карточки параллельно с тестом.
func quiet(l *Library) *Library {
	l.do = func(f func()) { f() }
	l.grid.do = func(func()) {}
	return l
}

// quietSearch — то же для экрана поиска.
func quietSearch(s *Search) *Search {
	s.do = func(f func()) { f() }
	s.grid.do = func(func()) {}
	return s
}

// Тесты проверяют русские подписи: язык интерфейса — русский.
func TestMain(m *testing.M) {
	i18n.Init("ru")
	os.Exit(m.Run())
}
