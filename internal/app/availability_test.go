package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"mangareader/internal/library"
	"mangareader/internal/model"
	"mangareader/internal/storage"
	"mangareader/internal/userdata"
)

// Индекс наличия строится из текущего списка галерей и обновляется при
// сканировании; осиротевшие записи user.db в него не попадают.
func TestAvailabilitySyncsWithLibrary(t *testing.T) {
	dir := t.TempDir()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "example.zip"))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "example.zip")
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
	links := library.LoadLinks(filepath.Join(t.TempDir(), "links.json"))
	if err := links.Set("example.zip", "https://Site.Example/g/1/"); err != nil {
		t.Fatal(err)
	}
	st := storage.NewMemSettings()
	src := library.NewSource(library.WithLinks(storage.NewFS(dir), links), nil)
	if _, err := src.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	store, _, err := userdata.Open(filepath.Join(t.TempDir(), "user.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	svc := NewForTestWithUserData(src, nil, st, store)
	if svc.Availability == nil {
		t.Fatal("сервис наличия не создан")
	}
	if key, ok := svc.Availability.LookupURL("http://site.example/g/1"); !ok || key != "local:example.zip" {
		t.Fatalf("URL не найден в индексе наличия: %q %v", key, ok)
	}
	if _, ok := svc.Availability.OpenTarget("local:example.zip"); !ok {
		t.Fatal("произведение не найдено по ключу")
	}
	// у произведения из библиотеки есть запись в user.db
	g, _ := src.Get(model.LocalKey("example.zip"))
	if _, err := store.Ensure("test", "example.zip", g.Fingerprint); err != nil {
		t.Fatal(err)
	}

	// файл удалён, библиотека пересканирована: запись user.db — сирота,
	// в индексе наличия произведения больше нет
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if _, err := src.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.Lookup("test", "example.zip"); err != nil || !ok {
		t.Fatalf("запись в user.db должна остаться сиротой: ok=%v err=%v", ok, err)
	}
	if _, ok := svc.Availability.OpenTarget("local:example.zip"); ok {
		t.Fatal("осиротевшая запись попала в индекс наличия")
	}
	if _, ok := svc.Availability.LookupURL("https://site.example/g/1/"); ok {
		t.Fatal("адрес удалённого произведения остался в индексе")
	}
	// настройки читаются из Settings на лету
	SetBrowserAvailabilityTitleMatch(st, true)
	if !svc.Availability.State().Settings.TitleMatch {
		t.Fatal("изменение настройки не видно сервису наличия")
	}
}
