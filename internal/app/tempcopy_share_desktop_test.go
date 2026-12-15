//go:build !android

package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"mangareader/internal/model"
	"mangareader/internal/paths"
	"mangareader/internal/storage"
)

func zipContents(t *testing.T, path string) map[string][]byte {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	out := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = data
	}
	return out
}

func zipEntry(files map[string][]byte, base string) ([]byte, bool) {
	for name, data := range files {
		if strings.EqualFold(path.Base(strings.ReplaceAll(name, `\`, "/")), base) {
			return data, true
		}
	}
	return nil, false
}

func TestTempCopyLifecycle(t *testing.T) {
	dir, s := portableWithExample(t)
	defer s.Close()
	edit(t, s, TagOp{TagAdd, model.NewTag("character", "alice")})
	edit(t, s, TagOp{TagHide, model.NewTag("tag", "tag 2")})

	origPath := filepath.Join(dir, paths.LibraryDirName, "example.zip")
	before, err := os.ReadFile(origPath)
	if err != nil {
		t.Fatal(err)
	}
	infoBefore, err := os.Stat(origPath)
	if err != nil {
		t.Fatal(err)
	}

	copyPath, err := s.TempCopy(exampleKey)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(filepath.Dir(copyPath)) })
	if base := filepath.Base(copyPath); base != "example.cbz" {
		t.Errorf("имя копии %q", base)
	}
	if filepath.Dir(copyPath) == filepath.Dir(origPath) {
		t.Error("копия создана рядом с оригиналом, а не в системной временной папке")
	}
	files := zipContents(t, copyPath)
	metaData, ok := zipEntry(files, "meta.json")
	if !ok {
		t.Fatal("в копии нет meta.json")
	}
	if _, ok := zipEntry(files, "ComicInfo.xml"); !ok {
		t.Fatal("в копии нет ComicInfo.xml")
	}
	if _, ok := files["example/1.jpg"]; !ok {
		t.Error("страницы оригинала не перенесены")
	}
	var meta struct {
		Title struct {
			English string `json:"english"`
		} `json:"title"`
		Tags []struct{ Type, Name string } `json:"tags"`
	}
	if err := json.Unmarshal(metaData, &meta); err != nil {
		t.Fatal(err)
	}
	hasAlice, hasTag2 := false, false
	for _, tg := range meta.Tags {
		if tg.Type == "character" && tg.Name == "alice" {
			hasAlice = true
		}
		if tg.Type == "tag" && tg.Name == "tag 2" {
			hasTag2 = true
		}
	}
	if !hasAlice || hasTag2 {
		t.Errorf("теги копии: %+v", meta.Tags)
	}

	// оригинал не тронут
	after, _ := os.ReadFile(origPath)
	if !bytes.Equal(after, before) {
		t.Error("оригинал изменился после создания временной копии")
	}
	infoAfter, _ := os.Stat(origPath)
	if !infoAfter.ModTime().Equal(infoBefore.ModTime()) || infoAfter.Size() != infoBefore.Size() {
		t.Error("размер или время изменения оригинала изменились")
	}
}

func TestTempCopyFromRarIsCbz(t *testing.T) {
	dir := t.TempDir()
	lib := filepath.Join(dir, paths.LibraryDirName)
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "formats", "plain.rar"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "vol1.cbr"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	s := newPortable("test", dir)
	defer s.Close()
	s.bg.Wait()
	if _, err := s.Library.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	k := model.LocalKey("vol1.cbr")
	g, ok := s.Library.Get(k)
	if !ok {
		t.Fatal("RAR не открыт библиотекой")
	}
	if _, err := s.EditTags(k, TagOp{TagAdd, model.NewTag("character", "alice")}); err != nil {
		t.Fatal(err)
	}
	copyPath, err := s.TempCopy(k)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(filepath.Dir(copyPath)) })
	if base := filepath.Base(copyPath); base != "vol1.cbz" {
		t.Fatalf("копия RAR: %q", base)
	}
	files := zipContents(t, copyPath)
	for _, pg := range g.Pages {
		if _, ok := files[pg.Name]; !ok {
			t.Errorf("страница %q не попала в CBZ-копию", pg.Name)
		}
	}
	metaData, ok := zipEntry(files, "meta.json")
	if !ok {
		t.Fatal("в копии RAR нет meta.json")
	}
	var meta struct {
		Tags []struct{ Type, Name string } `json:"tags"`
	}
	if err := json.Unmarshal(metaData, &meta); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tg := range meta.Tags {
		if tg.Type == "character" && tg.Name == "alice" {
			found = true
		}
	}
	if !found {
		t.Errorf("свой тег не попал в meta.json: %+v", meta.Tags)
	}
}

func TestShareTempArchiveCopyLivesUntilNextLaunch(t *testing.T) {
	_, s := portableWithExample(t)
	defer s.Close()
	edit(t, s, TagOp{TagAdd, model.NewTag("character", "alice")})

	var gotPath string
	var existsDuring bool
	prev := shareFilesFunc
	shareFilesFunc = func(paths []string, mime string) error {
		if len(paths) != 1 || mime != archiveMIME(paths[0]) {
			t.Errorf("ShareFiles(%v, %q)", paths, mime)
		}
		gotPath = paths[0]
		_, err := os.Stat(gotPath)
		existsDuring = err == nil
		return nil
	}
	t.Cleanup(func() { shareFilesFunc = prev })

	// успех: копия остаётся — получатель читает её после выбора приложения
	if err := s.ShareTempArchive(exampleKey); err != nil {
		t.Fatal(err)
	}
	if !existsDuring {
		t.Fatal("файл не существовал во время передачи")
	}
	if _, err := os.Stat(gotPath); err != nil {
		t.Fatalf("копия удалена до чтения получателем: %v", err)
	}

	// ошибка передачи (в том числе отмена) — копия тоже остаётся
	shareFilesFunc = func(paths []string, _ string) error {
		gotPath = paths[0]
		return errors.New("cancelled")
	}
	if err := s.ShareTempArchive(exampleKey); err == nil {
		t.Fatal("ожидалась ошибка передачи")
	}
	if _, err := os.Stat(gotPath); err != nil {
		t.Fatalf("копия удалена после ошибки: %v", err)
	}

	// очистка при следующем запуске приложения удаляет копии
	cleanupShareTemp()
	if _, err := os.Stat(gotPath); !os.IsNotExist(err) {
		t.Errorf("копия не удалена при старте: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(gotPath)); !os.IsNotExist(err) {
		t.Errorf("временная папка не удалена при старте: %v", err)
	}
}

func TestShareOriginalArchiveDirectPath(t *testing.T) {
	dir, s := portableWithExample(t)
	defer s.Close()
	var gotPath string
	prev := shareFilesFunc
	shareFilesFunc = func(paths []string, mime string) error {
		gotPath = paths[0]
		return nil
	}
	t.Cleanup(func() { shareFilesFunc = prev })

	if err := s.ShareOriginalArchive(exampleKey); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, paths.LibraryDirName, "example.zip")
	if gotPath != want {
		t.Errorf("передан путь %q, ожидался путь оригинала %q", gotPath, want)
	}
	if _, err := os.Stat(gotPath); err != nil {
		t.Errorf("файл оригинала не найден: %v", err)
	}

	// файл пропал — типизированная ошибка
	os.Remove(want)
	if err := s.ShareOriginalArchive(exampleKey); !errors.Is(err, ErrFileMissing) {
		t.Errorf("пропавший файл: %v", err)
	}
}

func TestMapFileErrTyped(t *testing.T) {
	if err := mapFileErr(syscall.ENOSPC); !errors.Is(err, storage.ErrNoSpace) {
		t.Errorf("ENOSPC: %v", err)
	}
	if err := mapFileErr(os.ErrNotExist); !errors.Is(err, ErrFileMissing) {
		t.Errorf("нет файла: %v", err)
	}
}
