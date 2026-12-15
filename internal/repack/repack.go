package repack

import (
	"archive/zip"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"unicode/utf8"

	"mangareader/internal/library"
	"mangareader/internal/storage"
)

// maxMetaSize ограничивает размер читаемого meta.json исходного архива.
const maxMetaSize = 4 << 20

const (
	metaName      = "meta.json"
	comicInfoName = "ComicInfo.xml"
)

// Rewrite читает архив src (zip, RAR или 7z) через контейнер library и пишет
// в w новый ZIP: все записи переносятся в исходном порядке с прежними именами
// и содержимым, meta.json и ComicInfo.xml заменяются (с сохранием исходного
// имени и регистра) или добавляются в корень. w обычно — примитив перезаписи
// storage.Writer.Rewrite: при ошибке оригинал остаётся целым.
func Rewrite(w io.Writer, src storage.File, m Metadata) error {
	c, err := library.OpenContainer(src)
	if err != nil {
		return err
	}
	defer c.Close()
	entries := c.Entries()

	metaEntry, hasMeta := findMetaEntry(entries)
	var originalMeta []byte
	if hasMeta {
		originalMeta, err = readEntry(c, metaEntry)
		if err != nil {
			return fmt.Errorf("reading %s: %w", metaEntry, err)
		}
	}
	metaData, err := BuildMetaJSON(originalMeta, m)
	if err != nil {
		return err
	}
	infoData, err := BuildComicInfo(m)
	if err != nil {
		return err
	}
	infoEntry, hasInfo := findComicInfoEntry(entries)

	zw := zip.NewWriter(w)
	replacedMeta, replacedInfo := false, false
	for _, e := range entries {
		switch {
		case hasMeta && !replacedMeta && e.Name == metaEntry:
			if err := writeBytes(zw, e.Name, metaData); err != nil {
				return err
			}
			replacedMeta = true
		case hasInfo && !replacedInfo && e.Name == infoEntry:
			if err := writeBytes(zw, e.Name, infoData); err != nil {
				return err
			}
			replacedInfo = true
		case e.IsDir:
			hdr := &zip.FileHeader{Name: e.Name, Method: zip.Store}
			hdr.SetMode(fs.ModeDir | 0o755)
			if _, err := zw.CreateHeader(hdr); err != nil {
				return fmt.Errorf("repacking %q: %w", e.Name, err)
			}
		default:
			if err := copyEntry(zw, c, e.Name); err != nil {
				return err
			}
		}
	}
	if !hasMeta {
		if err := writeBytes(zw, metaName, metaData); err != nil {
			return err
		}
	}
	if !hasInfo {
		if err := writeBytes(zw, comicInfoName, infoData); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("closing the repacked archive: %w", err)
	}
	return nil
}

func readEntry(c library.Container, name string) ([]byte, error) {
	rc, err := c.Open(name)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, maxMetaSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxMetaSize {
		return nil, fmt.Errorf("entry is too large")
	}
	return data, nil
}

func writeBytes(zw *zip.Writer, name string, data []byte) error {
	hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return fmt.Errorf("repacking %q: %w", name, err)
	}
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("repacking %q: %w", name, err)
	}
	return nil
}

func copyEntry(zw *zip.Writer, c library.Container, name string) error {
	rc, err := c.Open(name)
	if err != nil {
		return fmt.Errorf("reading %q: %w", name, err)
	}
	defer rc.Close()
	hdr := &zip.FileHeader{Name: name, Method: zip.Store}
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return fmt.Errorf("repacking %q: %w", name, err)
	}
	if _, err := io.Copy(w, rc); err != nil {
		return fmt.Errorf("repacking %q: %w", name, err)
	}
	return nil
}

// findMetaEntry ищет файл meta.json с наименьшей вложенностью — по тем же
// правилам, что internal/library (скрытые и __MACOSX пропускаются).
func findMetaEntry(entries []library.ArchiveEntry) (string, bool) {
	return findByName(entries, func(base string) bool {
		return strings.EqualFold(base, metaName)
	})
}

func findComicInfoEntry(entries []library.ArchiveEntry) (string, bool) {
	return findByName(entries, func(base string) bool {
		return strings.EqualFold(base, comicInfoName)
	})
}

func findByName(entries []library.ArchiveEntry, match func(base string) bool) (string, bool) {
	best, bestDepth := "", -1
	for _, e := range entries {
		if e.IsDir {
			continue
		}
		p := entryPath(e.Name)
		if isServicePath(p) {
			continue
		}
		if !match(path.Base(p)) {
			continue
		}
		d := strings.Count(p, "/")
		if bestDepth < 0 || d < bestDepth {
			best, bestDepth = e.Name, d
		}
	}
	return best, bestDepth >= 0
}

// entryPath и isServicePath повторяют правила классификации internal/library:
// путь со слешами «/», в UTF-8 «\» тоже разделитель; скрытые сегменты и
// __MACOSX — служебные.
func entryPath(name string) string {
	sep := func(r rune) bool { return r == '/' }
	if utf8.ValidString(name) {
		sep = func(r rune) bool { return r == '/' || r == '\\' }
	}
	segs := strings.FieldsFunc(name, sep)
	kept := segs[:0]
	for _, s := range segs {
		if s != "." {
			kept = append(kept, s)
		}
	}
	return strings.Join(kept, "/")
}

func isServicePath(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == "__MACOSX" || strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}
