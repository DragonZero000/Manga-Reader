package ui

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2/test"

	"mangareader/internal/app"
	"mangareader/internal/library"
	"mangareader/internal/model"
	"mangareader/internal/search"
	"mangareader/internal/storage"
)

// Открытие карточки произведения по ключу из фонового потока: маршрутизация
// ключа, отказ для неизвестного ключа и режим «Переключиться в приложение».
func TestOpenWorkByKey(t *testing.T) {
	a := test.NewTempApp(t)
	dir := t.TempDir()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "example.zip"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "example.zip"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	links := library.LoadLinks(filepath.Join(t.TempDir(), "links.json"))
	if err := links.Set("example.zip", "https://site.example/g/1/"); err != nil {
		t.Fatal(err)
	}
	src := library.NewSource(library.WithLinks(storage.NewFS(dir), links), nil)
	if _, err := src.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := storage.NewMemSettings()
	svc := app.NewForTest(src, search.NopIndex{}, st)
	s := NewShell(a, svc)
	drop := func(func()) {}
	s.Details.SetDispatcher(drop)
	s.Reader.SetDispatcher(drop)
	s.do = func(f func()) { f() }

	if err := s.OpenWorkByKey("local:missing.zip"); err == nil {
		t.Fatal("неизвестный ключ должен отклоняться")
	}
	if s.Details.Visible() {
		t.Fatal("карточка не должна открываться для неизвестного ключа")
	}

	if err := s.OpenWorkByKey("local:example.zip"); err != nil {
		t.Fatalf("открытие карточки: %v", err)
	}
	if !s.Details.Visible() || s.Details.Gallery().Key != model.LocalKey("example.zip") {
		t.Fatalf("карточка не открыта: visible=%v key=%v", s.Details.Visible(), s.Details.Gallery().Key)
	}

	// «Переключиться в приложение»: карточка не открывается
	s.Details.Close()
	app.SetBrowserAvailabilityClick(st, app.AvailabilityClickApp)
	s.do = func(f func()) { f() }
	if err := s.HandleAvailabilityClick("local:example.zip"); err != nil {
		t.Fatalf("переключение в приложение: %v", err)
	}
	if s.Details.Visible() {
		t.Fatal("при click=app карточка открываться не должна")
	}
}
