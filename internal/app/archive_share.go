package app

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"mangareader/internal/model"
	"mangareader/internal/share"
)

// archiveMIME — MIME-тип по расширению архива; по умолчанию ZIP (.cbz — это
// ZIP).
func archiveMIME(id string) string {
	switch strings.ToLower(path.Ext(id)) {
	case ".rar", ".cbr":
		return "application/vnd.rar"
	case ".7z", ".cb7":
		return "application/x-7z-compressed"
	}
	return "application/zip"
}

// shareFilesFunc — платформенный вызов передачи файлов; подменяется в тестах.
var shareFilesFunc = share.ShareFiles

// CanShareArchive сообщает, поддерживает ли платформа передачу архивов.
func (s *Services) CanShareArchive() bool { return share.CanShareFiles() }

// cleanupShareTemp удаляет остатки копий для передачи от прошлого запуска
// (копия оригинала на Android и временные пользовательские копии): выборщик
// приложений не сообщает момент чтения получателем, поэтому копии живут до
// следующего запуска приложения. Вызывать при старте, до шаринга.
func cleanupShareTemp() {
	root := os.TempDir()
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range entries {
		n := e.Name()
		if strings.HasPrefix(n, "mangareader-share-") || strings.HasPrefix(n, "mangareader-copy-") {
			_ = os.RemoveAll(filepath.Join(root, n))
		}
	}
}

// ShareOriginalArchive передаёт оригинал архива произведения k без изменений:
// на Windows — путь файла напрямую в буфер (CF_HDROP), на Android — копию в
// кэш-папке приложения; копия живёт до следующего запуска приложения.
// Вызывать вне UI-потока.
func (s *Services) ShareOriginalArchive(k model.Key) error {
	if k.Source != model.SourceLocal {
		return fmt.Errorf("gallery %s is not a local file", k)
	}
	p, _, err := s.originalArchivePath(k)
	if err != nil {
		return err
	}
	return shareFilesFunc([]string{p}, archiveMIME(k.ID))
}

// ShareTempArchive создаёт временную пользовательскую копию (перепакованный
// .cbz) и передаёт её. Оригинал не изменяется; копия живёт до следующего
// запуска приложения (удаляется cleanupShareTemp при старте). Вызывать вне
// UI-потока.
func (s *Services) ShareTempArchive(k model.Key) error {
	p, err := s.TempCopy(k)
	if err != nil {
		return err
	}
	return shareFilesFunc([]string{p}, archiveMIME(p))
}
