package app

import (
	"testing"
	"time"

	"mangareader/internal/i18n"
	"mangareader/internal/search"
	"mangareader/internal/storage"
)

func TestBrowserAvailability(t *testing.T) {
	s := storage.NewMemSettings()
	// значения по умолчанию
	if !BrowserAvailabilityShow(s) || !BrowserAvailabilityCurrentPage(s) || BrowserAvailabilityTitleMatch(s) {
		t.Fatal("дефолты показателей наличия")
	}
	if BrowserAvailabilityStyle(s) != AvailabilityStyleIconText || BrowserAvailabilityClick(s) != AvailabilityClickCard {
		t.Fatal("дефолты вида и клика")
	}
	if BrowserAvailabilityBlacklist(s) != "" {
		t.Fatal("чёрный список по умолчанию пуст")
	}
	got := AvailabilitySettings(s)
	if !got.Show || !got.CurrentPage || got.TitleMatch || got.Style != AvailabilityStyleIconText ||
		got.Click != AvailabilityClickCard || len(got.Domains) != 0 || got.Label == "" {
		t.Fatalf("AvailabilitySettings по умолчанию: %+v", got)
	}

	SetBrowserAvailabilityShow(s, false)
	SetBrowserAvailabilityStyle(s, AvailabilityStyleIcon)
	SetBrowserAvailabilityCurrentPage(s, false)
	SetBrowserAvailabilityTitleMatch(s, true)
	SetBrowserAvailabilityClick(s, AvailabilityClickApp)
	SetBrowserAvailabilityBlacklist(s, "site.example\nhttps://Example.org/x")
	if s.String(KeyBrowserAvailabilityShow, "") != "0" || s.String(KeyBrowserAvailabilityStyle, "") != "icon" ||
		s.String(KeyBrowserAvailabilityCurrentPage, "") != "0" || s.String(KeyBrowserAvailabilityTitleMatch, "") != "1" ||
		s.String(KeyBrowserAvailabilityClick, "") != "app" {
		t.Fatalf("сохранение значений: %+v", s)
	}
	got = AvailabilitySettings(s)
	if got.Show || got.Style != AvailabilityStyleIcon || got.CurrentPage || !got.TitleMatch ||
		got.Click != AvailabilityClickApp || len(got.Domains) != 2 {
		t.Fatalf("AvailabilitySettings после смены: %+v", got)
	}

	// неизвестные значения — дефолты
	for k, v := range map[string]string{
		KeyBrowserAvailabilityShow:        "что-то",
		KeyBrowserAvailabilityStyle:       "bad",
		KeyBrowserAvailabilityCurrentPage: "maybe",
		KeyBrowserAvailabilityTitleMatch:  "true",
		KeyBrowserAvailabilityClick:       "other",
	} {
		s.SetString(k, v)
	}
	if !BrowserAvailabilityShow(s) || BrowserAvailabilityStyle(s) != AvailabilityStyleIconText ||
		!BrowserAvailabilityCurrentPage(s) || BrowserAvailabilityTitleMatch(s) ||
		BrowserAvailabilityClick(s) != AvailabilityClickCard {
		t.Fatal("неизвестные значения должны давать значения по умолчанию")
	}
	if s.String(KeyBrowserAvailabilityBlacklist, "") == "" {
		t.Fatal("чёрный список потерян")
	}
}

func TestSearchMode(t *testing.T) {
	s := storage.NewMemSettings()
	if m := SearchMode(s); m != SearchModeDynamic {
		t.Fatalf("по умолчанию %q", m)
	}
	s.SetString(KeySearchMode, SearchModeSubmit)
	if m := SearchMode(s); m != SearchModeSubmit {
		t.Fatalf("после выбора %q", m)
	}
	s.SetString(KeySearchMode, "что-то")
	if m := SearchMode(s); m != SearchModeDynamic {
		t.Fatalf("неизвестное значение %q", m)
	}
}

func TestSearchTabSuggest(t *testing.T) {
	s := storage.NewMemSettings()
	if !SearchTabSuggest(s) {
		t.Fatal("по умолчанию Tab должен выбирать подсказку")
	}
	SetSearchTabSuggest(s, false)
	if SearchTabSuggest(s) || s.String(KeySearchTabSuggest, "") != "0" {
		t.Fatal("выключение не сохранилось")
	}
	SetSearchTabSuggest(s, true)
	if !SearchTabSuggest(s) || s.String(KeySearchTabSuggest, "") != "1" {
		t.Fatal("включение не сохранилось")
	}
	// отсутствующее и неизвестное значение — включено
	for _, v := range []string{"", "true", "что-то"} {
		s.SetString(KeySearchTabSuggest, v)
		if !SearchTabSuggest(s) {
			t.Fatalf("значение %q: Tab выключен", v)
		}
	}
}

func TestRandomMode(t *testing.T) {
	s := storage.NewMemSettings()
	if m := RandomMode(s); m != RandomModeRepeat {
		t.Fatalf("по умолчанию %q", m)
	}
	SetRandomMode(s, RandomModeNoRepeat)
	if m := RandomMode(s); m != RandomModeNoRepeat || s.String(KeyRandomMode, "") != RandomModeNoRepeat {
		t.Fatalf("после выбора %q", m)
	}
	s.SetString(KeyRandomMode, "что-то")
	if m := RandomMode(s); m != RandomModeRepeat {
		t.Fatalf("неизвестное значение %q", m)
	}
}

func TestUILanguage(t *testing.T) {
	s := storage.NewMemSettings()
	if l := UILanguage(s); l != i18n.Auto {
		t.Fatalf("по умолчанию %q", l)
	}
	SetUILanguage(s, "en")
	if l := UILanguage(s); l != "en" || s.String(KeyUILanguage, "") != "en" {
		t.Fatalf("после выбора %q", l)
	}
}

func TestDisplayMax60(t *testing.T) {
	s := storage.NewMemSettings()
	if DisplayMax60(s) {
		t.Fatal("по умолчанию 60 Гц должно быть выключено")
	}
	SetDisplayMax60(s, true)
	if !DisplayMax60(s) || s.String(KeyDisplayMax60, "") != "1" {
		t.Fatal("включение не сохранилось")
	}
	SetDisplayMax60(s, false)
	if DisplayMax60(s) {
		t.Fatal("выключение не сохранилось")
	}
}

func TestGridColumns(t *testing.T) {
	s := storage.NewMemSettings()
	if n := GridColumns(s); n != 3 {
		t.Fatalf("по умолчанию %d", n)
	}
	for _, n := range []int{2, 4, 3} {
		SetGridColumns(s, n)
		if got := GridColumns(s); got != n {
			t.Fatalf("после выбора %d: %d", n, got)
		}
	}
	for _, v := range []string{"1", "5", "0", "что-то"} {
		s.SetString(KeyGridColumns, v)
		if n := GridColumns(s); n != 3 {
			t.Fatalf("неизвестное значение %q: %d", v, n)
		}
	}
}

func TestGridSize(t *testing.T) {
	s := storage.NewMemSettings()
	if v := GridSize(s); v != GridSizeMedium {
		t.Fatalf("по умолчанию %q", v)
	}
	for _, v := range []string{GridSizeSmall, GridSizeLarge, GridSizeMedium} {
		SetGridSize(s, v)
		if got := GridSize(s); got != v {
			t.Fatalf("после выбора %q: %q", v, got)
		}
	}
	s.SetString(KeyGridSize, "xl")
	if v := GridSize(s); v != GridSizeMedium {
		t.Fatalf("неизвестное значение %q", v)
	}
}

func TestRetention(t *testing.T) {
	s := storage.NewMemSettings()
	if d := RetentionDays(s); d != 30 || Retention(s) != 30*24*time.Hour {
		t.Fatalf("по умолчанию %d дней, %v", d, Retention(s))
	}
	for _, n := range []int{1, 45, 0, MaxRetentionDays} {
		SetRetentionDays(s, n)
		if got := RetentionDays(s); got != n || Retention(s) != time.Duration(n)*24*time.Hour {
			t.Fatalf("после выбора %d: %d, %v", n, got, Retention(s))
		}
	}
	for _, v := range []string{"-1", "36501", "abc", "1.5", ""} {
		s.SetString(KeyRetention, v)
		if d := RetentionDays(s); d != DefaultRetentionDays {
			t.Fatalf("недопустимое значение %q: %d", v, d)
		}
	}
}

func TestReaderDirection(t *testing.T) {
	s := storage.NewMemSettings()
	if d := ReaderDirection(s); d != ReaderDirectionLTR {
		t.Fatalf("по умолчанию %q", d)
	}
	SetReaderDirection(s, ReaderDirectionRTL)
	if d := ReaderDirection(s); d != ReaderDirectionRTL || s.String(KeyReaderDirection, "") != ReaderDirectionRTL {
		t.Fatalf("после выбора %q", d)
	}
	s.SetString(KeyReaderDirection, "что-то")
	if d := ReaderDirection(s); d != ReaderDirectionLTR {
		t.Fatalf("неизвестное значение %q", d)
	}
}

func TestReaderDoubleTap(t *testing.T) {
	s := storage.NewMemSettings()
	if v, d := ReaderDoubleTapValue(s), ReaderDoubleTap(s); v != "200" || d != 2 {
		t.Fatalf("по умолчанию %q %v", v, d)
	}
	SetReaderDoubleTap(s, "250")
	if d := ReaderDoubleTap(s); d != 2.5 {
		t.Fatalf("250: %v", d)
	}
	SetReaderDoubleTap(s, ReaderDoubleTapOff)
	if d := ReaderDoubleTap(s); d != 0 {
		t.Fatalf("выключен: %v", d)
	}
	s.SetString(KeyReaderDoubleTap, "999")
	if v := ReaderDoubleTapValue(s); v != "200" {
		t.Fatalf("неизвестное значение %q", v)
	}
}

func TestStartSort(t *testing.T) {
	s := storage.NewMemSettings()
	if v := StartSort(s); v != search.DefaultSort {
		t.Fatalf("по умолчанию %+v", v)
	}
	for _, want := range []search.Sort{
		{Field: search.FieldTitle}, {Field: search.FieldPages, Desc: true},
		{Field: search.FieldSize}, {Field: search.FieldUploaded, Desc: true}, {Field: search.FieldAdded},
	} {
		SetStartSort(s, want)
		if got := StartSort(s); got != want {
			t.Fatalf("записали %+v, прочитали %+v", want, got)
		}
	}
	s.SetString(KeySortField, "что-то")
	if v := StartSort(s); v != search.DefaultSort {
		t.Fatalf("неизвестное поле %+v", v)
	}
	s.SetString(KeySortField, "favorites") // существует, но в UI недоступно
	if v := StartSort(s); v != search.DefaultSort {
		t.Fatalf("поле вне списка UI %+v", v)
	}
}
