package app

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"mangareader/internal/model"
	"mangareader/internal/repack"
)

// TempCopy создаёт временную пользовательскую копию архива произведения k
// (всегда перепакованный .cbz) в системной временной папке. Оригинал не
// изменяется; копия живёт до следующего запуска приложения (удаляется
// cleanupShareTemp при старте). Вызывать вне UI-потока.
func (s *Services) TempCopy(k model.Key) (string, error) {
	if k.Source != model.SourceLocal {
		return "", fmt.Errorf("gallery %s is not a local file", k)
	}
	g, ok := s.Library.Get(k)
	if !ok {
		return "", fmt.Errorf("gallery %s not found", k)
	}
	dir, err := os.MkdirTemp("", "mangareader-copy-*")
	if err != nil {
		return "", mapFileErr(err)
	}
	cleanup := func() { os.RemoveAll(dir) }
	base := strings.TrimSuffix(path.Base(k.ID), path.Ext(k.ID)) + ".cbz"
	if base == ".cbz" || base == "" {
		base = "copy.cbz"
	}
	name := filepath.Join(dir, base)
	f, err := os.Create(name)
	if err != nil {
		cleanup()
		return "", mapFileErr(err)
	}
	src, err := s.Library.OpenArchive(k)
	if err != nil {
		f.Close()
		cleanup()
		return "", mapFileErr(err)
	}
	repackErr := repack.Rewrite(f, src, metadataOf(g))
	src.Close()
	if closeErr := f.Close(); repackErr == nil {
		repackErr = closeErr
	}
	if repackErr != nil {
		cleanup()
		return "", mapFileErr(repackErr)
	}
	return name, nil
}
