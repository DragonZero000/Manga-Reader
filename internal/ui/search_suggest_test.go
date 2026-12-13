package ui

import (
	"reflect"
	"testing"
	"time"

	"fyne.io/fyne/v2"
)

func TestSearchSuggestionsInShell(t *testing.T) {
	s, _, pump := newTestShell(t)
	sc := s.Search()
	sc.SetSuggestDelay(20 * time.Millisecond)
	sc.TypeText("tag")
	waitUI(t, pump, "подсказки", func() bool { return sc.SuggestionVisible() })
	if got := len(sc.Suggestions()); got != 3 {
		t.Fatalf("подсказок %d", got)
	}
	if !sc.AcceptsTab() {
		t.Fatal("Tab должен перехватываться")
	}
	sc.PressKey(fyne.KeyDown)
	sc.PressKey(fyne.KeyEnter)
	if got := sc.Query(); got != `tag:"tag 1"` {
		t.Fatalf("подставлено %q", got)
	}
	if sc.SuggestionVisible() {
		t.Fatal("после выбора список должен скрыться")
	}
	settle(pump)
	if sc.StatusText() != "Найдено: 1" {
		t.Fatalf("статус %q", sc.StatusText())
	}
}

func TestSearchTabSettingImmediate(t *testing.T) {
	s, _, pump := newTestShell(t)
	sc := s.Search()
	sc.SetSuggestDelay(20 * time.Millisecond)
	sc.TypeText("tag")
	waitUI(t, pump, "подсказки", func() bool { return sc.SuggestionVisible() })

	s.Settings().TabSuggestCheck().SetChecked(false)
	if sc.AcceptsTab() {
		t.Fatal("выключенная настройка не применилась сразу")
	}
	// Enter продолжает выбирать активную подсказку
	sc.PressKey(fyne.KeyDown)
	sc.PressKey(fyne.KeyEnter)
	if got := sc.Query(); got != `tag:"tag 1"` {
		t.Fatalf("Enter после выключения Tab: %q", got)
	}
}

func TestSearchHighlightTerms(t *testing.T) {
	s, _, pump := newTestShell(t)
	sc := s.Search()
	sc.SetQuery("english -tag:x title:name")
	waitUI(t, pump, "результаты", func() bool { return sc.StatusText() == "Найдено: 1" })
	if got, want := sc.HighlightTerms(), []string{"english", "name"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("термины подсветки %q, want %q", got, want)
	}

	sc.SetQuery("tag:japanese")
	waitUI(t, pump, "результаты по тегу", func() bool { return len(sc.HighlightTerms()) == 0 })
	if got := sc.HighlightTerms(); len(got) != 0 {
		t.Fatalf("подсветка по тегу: %q", got)
	}
}

func TestSearchEmptyClearAndChips(t *testing.T) {
	s, _, pump := newTestShell(t)
	sc := s.Search()
	sc.TypeText(`english -school -"magic girl" -tag:x`)
	if got := sc.ChipLabels(); len(got) != 2 || got[1] != "magic girl" {
		t.Fatalf("чипы %q", got)
	}
	sc.SetQuery("zzzz")
	waitUI(t, pump, "пусто", func() bool { return sc.StatusText() == "Ничего не найдено" })
	if !sc.EmptyClearVisible() {
		t.Fatal("для пустой выдачи нужна кнопка очистки")
	}
	sc.Clear()
	if sc.ChipsVisible() || sc.SuggestionVisible() || sc.Query() != "" {
		t.Fatalf("очистка: %q, чипы %v", sc.Query(), sc.ChipsVisible())
	}
}
