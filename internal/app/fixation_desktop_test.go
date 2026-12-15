//go:build !android

package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"mangareader/internal/model"
	"mangareader/internal/paths"
)

func TestFixatePreservesIdentityAndProgress(t *testing.T) {
	dir, s := portableWithExample(t)
	edit(t, s, TagOp{TagAdd, model.NewTag("character", "alice")})
	edit(t, s, TagOp{TagHide, model.NewTag("tag", "tag 2")})
	g, ok := s.Library.Get(exampleKey)
	if !ok {
		t.Fatal("галерея не найдена")
	}
	uid, ok, err := s.UserData.Lookup(s.UserDataKey(), exampleKey.ID)
	if err != nil || !ok {
		t.Fatalf("запись произведения: %d %v %v", uid, ok, err)
	}
	s.Progress.Save(g, 1)
	if !s.Progress.Flush(time.Second) {
		t.Fatal("прогресс не сохранён")
	}

	updated, err := s.Fixate(context.Background(), exampleKey, false)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Fingerprint != g.Fingerprint {
		t.Errorf("отпечаток изменился: %s → %s", g.Fingerprint, updated.Fingerprint)
	}
	if len(updated.Custom) != 0 || len(updated.Hidden) != 0 {
		t.Errorf("наложение осталось: %+v %+v", updated.Custom, updated.Hidden)
	}
	if !updated.HasTag(model.NewTag("character", "alice")) {
		t.Errorf("свой тег не стал оригинальным: %v", updated.Tags)
	}
	if updated.HasTag(model.NewTag("tag", "tag 2")) {
		t.Errorf("скрытый тег вернулся: %v", updated.Tags)
	}
	if got := find(t, s.Index, "character:alice"); !reflect.DeepEqual(got, []string{"example.zip"}) {
		t.Errorf("поиск после фиксации: %v", got)
	}
	if got := find(t, s.Index, `tag:"tag 2"`); len(got) != 0 {
		t.Errorf("скрытый тег найден в поиске: %v", got)
	}
	if got, ok, err := s.UserData.Lookup(s.UserDataKey(), exampleKey.ID); err != nil || !ok || got != uid {
		t.Errorf("запись произведения изменилась: %d/%d %v %v", got, uid, ok, err)
	}
	if ok := s.Progress.Has(updated); !ok {
		t.Fatal("прогресс потерян")
	}
	if page, ok, _ := s.Progress.Resume(updated); !ok || page != 1 {
		t.Errorf("страница продолжения %d (%v)", page, ok)
	}
	s.Close()

	// после перезапуска каталог и поиск видят зафиксированные теги
	s2 := newPortable("test", dir)
	defer s2.Close()
	s2.bg.Wait()
	g2, ok := s2.Library.Get(exampleKey)
	if !ok {
		t.Fatal("галерея из каталога не найдена")
	}
	if !g2.HasTag(model.NewTag("character", "alice")) || len(g2.Custom) != 0 || len(g2.Hidden) != 0 {
		t.Errorf("галерея из каталога после фиксации: tags=%v custom=%v hidden=%v", g2.Tags, g2.Custom, g2.Hidden)
	}
	if g2.HasTag(model.NewTag("tag", "tag 2")) {
		t.Errorf("скрытый тег снова в галерее: %v", g2.Tags)
	}
	// типы без поля в ComicInfo не должны превращаться в теги при
	// перечитывании зафиксированного архива (parody оставалась в meta.json,
	// но дублем попадала в блок «Теги» через ComicInfo.Tags)
	if g2.HasTag(model.NewTag("tag", "parody:parody 1")) {
		t.Errorf("пародия попала в блок тегов дублем: %v", g2.Tags)
	}
	if !g2.HasTag(model.NewTag("parody", "parody 1")) {
		t.Errorf("пародия потерялась после фиксации: %v", g2.Tags)
	}
	if got := find(t, s2.Index, "character:alice"); !reflect.DeepEqual(got, []string{"example.zip"}) {
		t.Errorf("индекс после перезапуска: %v", got)
	}
	if !s2.Progress.Has(g2) {
		t.Error("прогресс не пережил перезапуск после фиксации")
	}
	if got, ok, err := s2.UserData.Lookup(s2.UserDataKey(), exampleKey.ID); err != nil || !ok || got != uid {
		t.Errorf("запись произведения после перезапуска: %d/%d %v %v", got, uid, ok, err)
	}
}

func TestFixateInUse(t *testing.T) {
	dir, s := portableWithExample(t)
	defer s.Close()
	edit(t, s, TagOp{TagAdd, model.NewTag("character", "alice")})
	lib := filepath.Join(dir, paths.LibraryDirName, "example.zip")
	before, err := os.ReadFile(lib)
	if err != nil {
		t.Fatal(err)
	}
	// открытость передаётся вызывающим (проверка на UI-потоке в оболочке)
	if _, err := s.Fixate(context.Background(), exampleKey, true); !errors.Is(err, ErrWorkInUse) {
		t.Fatalf("открытое в читалке произведение: %v", err)
	}
	after, _ := os.ReadFile(lib)
	if string(after) != string(before) {
		t.Fatal("файл изменился при отказе фиксации")
	}
	if g, _ := s.Library.Get(exampleKey); len(g.Custom) != 1 {
		t.Fatalf("свои теги изменены: %v", g.Custom)
	}
}

func TestFixateRejectsNonZip(t *testing.T) {
	dir := t.TempDir()
	lib := filepath.Join(dir, paths.LibraryDirName)
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "formats", "plain.rar"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "plain.rar"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	s := newPortable("test", dir)
	defer s.Close()
	s.bg.Wait()
	if _, err := s.Library.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	k := model.LocalKey("plain.rar")
	if _, ok := s.Library.Get(k); !ok {
		t.Fatal("RAR не открыт библиотекой")
	}
	if _, err := s.Fixate(context.Background(), k, false); !errors.Is(err, ErrNotZipFamily) {
		t.Fatalf("RAR: %v", err)
	}
}

func TestFixateMissingFile(t *testing.T) {
	dir, s := portableWithExample(t)
	defer s.Close()
	edit(t, s, TagOp{TagAdd, model.NewTag("character", "alice")})
	if err := os.Remove(filepath.Join(dir, paths.LibraryDirName, "example.zip")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Fixate(context.Background(), exampleKey, false); !errors.Is(err, ErrFileMissing) {
		t.Fatalf("пропавший файл: %v", err)
	}
}
