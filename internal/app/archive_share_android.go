//go:build android

package app

import (
	"io"
	"os"
	"path"
	"path/filepath"

	"mangareader/internal/model"
)

// originalArchivePath на Android: копия оригинала в кэш-папке приложения
// (os.TempDir()) с исходным именем файла. cleanup (для путей ошибок внутри)
// удаляет временную папку; после успешной передачи копия живёт до
// следующего запуска приложения (cleanupShareTemp при старте).
func (s *Services) originalArchivePath(k model.Key) (string, func(), error) {
	dir, err := os.MkdirTemp("", "mangareader-share-*")
	if err != nil {
		return "", nil, mapFileErr(err)
	}
	cleanup := func() { os.RemoveAll(dir) }
	name := filepath.Join(dir, path.Base(k.ID))
	src, err := s.Library.OpenArchive(k)
	if err != nil {
		cleanup()
		return "", nil, mapFileErr(err)
	}
	defer src.Close()
	dst, err := os.Create(name)
	if err != nil {
		cleanup()
		return "", nil, mapFileErr(err)
	}
	_, cpErr := io.Copy(dst, io.NewSectionReader(src, 0, src.Size()))
	if closeErr := dst.Close(); cpErr == nil {
		cpErr = closeErr
	}
	if cpErr != nil {
		cleanup()
		return "", nil, mapFileErr(cpErr)
	}
	return name, cleanup, nil
}
