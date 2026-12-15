package storage

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
)

// ErrNoSpace — в хранилище не хватает места для записи.
var ErrNoSpace = errors.New("not enough free space")

// Writer — хранилище, которое умеет перезаписывать содержимое файла.
// Необязательный интерфейс: реализации — FS (tmp + rename) и SAF на Android
// (новый документ, удаление старого, переименование).
type Writer interface {
	// Rewrite заменяет содержимое существующего файла relPath данными,
	// которые пишет write. До успешного завершения write оригинал остаётся
	// целым; при ошибке временные данные удаляются.
	Rewrite(relPath string, write func(w io.Writer) error) error
}

// WriterOf возвращает запись хранилища st, заглядывая в обёртки (метод
// Unwrap); false — запись не поддерживается.
func WriterOf(st Storage) (Writer, bool) {
	for st != nil {
		if w, ok := st.(Writer); ok {
			return w, true
		}
		u, ok := st.(interface{ Unwrap() Storage })
		if !ok {
			break
		}
		st = u.Unwrap()
	}
	return nil, false
}

// Rewrite FS: временный файл рядом с целью и атомарная замена (os.Rename).
func (s *FS) Rewrite(relPath string, write func(w io.Writer) error) error {
	if s.root == "" {
		return fmt.Errorf("%w: folder is not set", ErrUnavailable)
	}
	p, err := s.path(relPath)
	if err != nil {
		return err
	}
	info, err := os.Stat(p)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("rewriting %q: this is a folder", relPath)
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".rewrite-*.tmp")
	if err != nil {
		log.Printf("storage: rewriting %s: %v", relPath, err)
		return rewriteError(relPath, err)
	}
	tmpName := tmp.Name()
	fail := func(cause error) error {
		tmp.Close()
		if err := os.Remove(tmpName); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("storage: removing temporary file for %s: %v", relPath, err)
		}
		log.Printf("storage: rewriting %s: %v", relPath, cause)
		return rewriteError(relPath, cause)
	}
	if err := write(tmp); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		log.Printf("storage: rewriting %s: %v", relPath, err)
		return rewriteError(relPath, err)
	}
	if err := os.Rename(tmpName, p); err != nil {
		os.Remove(tmpName)
		log.Printf("storage: rewriting %s: %v", relPath, err)
		return rewriteError(relPath, err)
	}
	return nil
}

// IsNoSpace сообщает, что ошибка вызвана нехваткой места.
func IsNoSpace(err error) bool { return isNoSpace(err) }

// rewriteError приводит ошибку записи к типизированному виду.
func rewriteError(relPath string, err error) error {
	switch {
	case isNoSpace(err):
		return fmt.Errorf("%w: %s: %v", ErrNoSpace, relPath, err)
	case isBusy(err):
		return fmt.Errorf("%w: %v", ErrBusy, err)
	}
	return fmt.Errorf("writing %q: %w", relPath, err)
}
