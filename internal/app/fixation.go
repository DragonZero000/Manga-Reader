package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"time"

	"mangareader/internal/library"
	"mangareader/internal/model"
	"mangareader/internal/repack"
	"mangareader/internal/storage"
)

// Ошибки фиксации и передачи архивов; текст для пользователя — в UI.
var (
	// ErrNotZipFamily — фиксировать можно только архивы ZIP/CBZ.
	ErrNotZipFamily = errors.New("only ZIP and CBZ archives can be fixed")
	// ErrWorkInUse — произведение открыто в читалке.
	ErrWorkInUse = errors.New("the work is open in the reader")
	// ErrFileMissing — файл архива пропал (удалён или перемещён вне приложения).
	ErrFileMissing = errors.New("the archive file is missing")
)

// metadataOf собирает данные пользовательской версии из галереи.
func metadataOf(g model.Gallery) repack.Metadata {
	m := repack.Metadata{
		Title:     g.Title,
		Tags:      g.EffectiveTags(),
		SourceURL: g.SourceURL,
		PageCount: len(g.Pages),
	}
	if !g.Uploaded.IsZero() {
		if u := g.Uploaded.Unix(); u > 0 {
			m.Uploaded = uint32(u)
		}
	}
	return m
}

// mapFileErr приводит ошибку файла архива к типизированному виду: пропавший
// файл — ErrFileMissing, нехватка места остаётся storage.ErrNoSpace.
func mapFileErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, storage.ErrNoSpace) {
		return err
	}
	if storage.IsNoSpace(err) {
		return fmt.Errorf("%w: %v", storage.ErrNoSpace, err)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %v", ErrFileMissing, err)
	}
	return err
}

// Fixate запекает действующие теги и ссылку источника в архив произведения k:
// перезаписывает meta.json и ComicInfo.xml, удаляет записи своих и скрытых
// тегов в user.db, пересканирует библиотеку и возвращает обновлённую
// галерею. inUse — произведение открыто в читалке (проверку выполняет
// вызывающий на UI-потоке; чтение состояния виджетов из фоновой горутины
// запрещено). Вызывать вне UI-потока.
func (s *Services) Fixate(ctx context.Context, k model.Key, inUse bool) (model.Gallery, error) {
	if s.UserData == nil {
		return model.Gallery{}, ErrUserDataUnavailable
	}
	if k.Source != model.SourceLocal {
		return model.Gallery{}, fmt.Errorf("gallery %s is not a local file", k)
	}
	if inUse {
		return model.Gallery{}, ErrWorkInUse
	}
	g, ok := s.Library.Get(k)
	if !ok {
		return model.Gallery{}, fmt.Errorf("gallery %s not found", k)
	}
	zipOK, err := s.Library.IsZipFamily(k)
	if err != nil {
		return model.Gallery{}, mapFileErr(err)
	}
	if !zipOK {
		return model.Gallery{}, ErrNotZipFamily
	}

	meta := metadataOf(g)
	err = s.Library.RewriteArchive(k, func(out io.Writer) error {
		src, err := s.Library.OpenArchive(k)
		if err != nil {
			return err
		}
		defer src.Close()
		return repack.Rewrite(out, src, meta)
	})
	if err != nil {
		return model.Gallery{}, mapFileErr(err)
	}

	uid, ok, err := s.UserData.Lookup(s.UserDataKey(), k.ID)
	if err != nil {
		return model.Gallery{}, fmt.Errorf("resetting tags: %w", err)
	}
	if ok {
		if err := s.UserData.DropTags(uid); err != nil {
			return model.Gallery{}, fmt.Errorf("resetting tags: %w", err)
		}
	}

	// архив изменился — разбираем заново и пересканируем библиотеку
	s.Library.Invalidate(k.ID)
	for {
		if ctx.Err() != nil {
			return model.Gallery{}, ctx.Err()
		}
		if _, err := s.Library.Scan(ctx); err == nil {
			break
		} else if !errors.Is(err, library.ErrScanInProgress) {
			return model.Gallery{}, fmt.Errorf("rescanning the library: %w", err)
		}
		select {
		case <-ctx.Done():
			return model.Gallery{}, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
	if updated, ok := s.Library.Get(k); ok {
		return updated, nil
	}
	return model.Gallery{}, fmt.Errorf("gallery %s not found after rescanning", k)
}
