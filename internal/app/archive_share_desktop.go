//go:build !android

package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"mangareader/internal/model"
	"mangareader/internal/storage"
)

// originalArchivePath на ПК: путь файла в папке библиотеки напрямую (без
// копирования). Файла нет — ErrFileMissing.
func (s *Services) originalArchivePath(k model.Key) (string, func(), error) {
	root := s.Library.Root()
	if root == "" {
		return "", nil, fmt.Errorf("%w: library folder is not selected", storage.ErrUnavailable)
	}
	p, err := filepath.Abs(filepath.Join(root, filepath.FromSlash(k.ID)))
	if err != nil {
		return "", nil, err
	}
	if _, err := os.Stat(p); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil, fmt.Errorf("%w: %v", ErrFileMissing, err)
		}
		return "", nil, err
	}
	return p, func() {}, nil
}
