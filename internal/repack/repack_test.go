package repack

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"mangareader/internal/library"
	"mangareader/internal/model"
	"mangareader/internal/storage"
)

type zipFile struct {
	name string
	data []byte
}

func writeZip(t *testing.T, path string, files ...zipFile) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := zw.Create(f.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(f.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readZip(t *testing.T, path string) map[string][]byte {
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

func entryNames(t *testing.T, path string) []string {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	out := make([]string, len(zr.File))
	for i, f := range zr.File {
		out[i] = f.Name
	}
	return out
}

func readGallery(t *testing.T, dir, rel string) model.Gallery {
	t.Helper()
	info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	st := storage.NewFS(dir)
	f, err := st.Open(rel)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	g, _, err := library.ReadArchive(f, rel, storage.Entry{RelPath: rel, Size: info.Size(), ModTime: info.ModTime()}, rel)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func withFSWriter(t *testing.T, st *storage.FS, rel string, m Metadata) error {
	t.Helper()
	w, ok := storage.WriterOf(st)
	if !ok {
		t.Fatal("FS не поддерживает перезапись")
	}
	return w.Rewrite(rel, func(out io.Writer) error {
		src, err := st.Open(rel)
		if err != nil {
			return err
		}
		defer src.Close()
		return Rewrite(out, src, m)
	})
}

func effectiveTags(orig []model.Tag) []model.Tag {
	var out []model.Tag
	for _, t := range orig {
		if t == tag("tag", "tag 2") {
			continue
		}
		out = append(out, t)
	}
	return append(out, tag("character", "alice"))
}

func TestRewriteReferenceArchive(t *testing.T) {
	dir := t.TempDir()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "example.zip"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "example.zip")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	before := readGallery(t, dir, "example.zip")
	beforeFiles := readZip(t, path)
	tags := effectiveTags(before.Tags)
	m := Metadata{
		Title:     before.Title,
		Tags:      tags,
		SourceURL: "https://site.example/g/535147/",
		PageCount: len(before.Pages),
		Uploaded:  uint32(before.Uploaded.Unix()),
	}
	st := storage.NewFS(dir)
	if err := withFSWriter(t, st, "example.zip", m); err != nil {
		t.Fatal(err)
	}

	after := readGallery(t, dir, "example.zip")
	if after.Fingerprint != before.Fingerprint {
		t.Fatalf("отпечаток изменился: %s → %s", before.Fingerprint, after.Fingerprint)
	}
	if len(after.Pages) != len(before.Pages) {
		t.Fatalf("страниц %d, было %d", len(after.Pages), len(before.Pages))
	}
	for i := range after.Pages {
		if after.Pages[i].Name != before.Pages[i].Name {
			t.Fatalf("имя страницы %d: %q → %q", i, before.Pages[i].Name, after.Pages[i].Name)
		}
	}
	afterFiles := readZip(t, path)
	for name, want := range beforeFiles {
		if strings.HasSuffix(name, "meta.json") || strings.EqualFold(filepath.Base(name), "ComicInfo.xml") {
			continue
		}
		if got, ok := afterFiles[name]; !ok || !bytes.Equal(got, want) {
			t.Errorf("запись %q изменена или пропала", name)
		}
	}
	// имя и вложенность meta.json сохранены
	if _, ok := afterFiles["example/meta.json"]; !ok {
		t.Fatalf("meta.json потерян: %v", entryNames(t, path))
	}

	var meta map[string]json.RawMessage
	if err := json.Unmarshal(afterFiles["example/meta.json"], &meta); err != nil {
		t.Fatal(err)
	}
	if string(meta["id"]) != "535147" {
		t.Errorf("id не сохранён: %s", meta["id"])
	}
	if string(meta["url"]) != `"https://site.example/g/535147/"` {
		t.Errorf("url = %s", meta["url"])
	}
	var metaTags []struct{ Type, Name string }
	if err := json.Unmarshal(meta["tags"], &metaTags); err != nil {
		t.Fatal(err)
	}
	var gotTagStrings []string
	for _, mt := range metaTags {
		gotTagStrings = append(gotTagStrings, mt.Type+":"+mt.Name)
	}
	var wantTagStrings []string
	for _, tg := range tags {
		wantTagStrings = append(wantTagStrings, tg.String())
	}
	if !slices.Equal(gotTagStrings, wantTagStrings) {
		t.Errorf("теги meta.json: %v, ожидались %v", gotTagStrings, wantTagStrings)
	}
	// скрытый tag 2 отсутствует в архиве
	if strings.Contains(string(afterFiles["example/meta.json"]), "tag 2") {
		t.Errorf("tag 2 остался в meta.json")
	}

	info, ok := afterFiles["ComicInfo.xml"]
	if !ok {
		t.Fatalf("ComicInfo.xml не добавлен: %v", entryNames(t, path))
	}
	var ci struct {
		Title       string `xml:"Title"`
		Web         string `xml:"Web"`
		PageCount   int    `xml:"PageCount"`
		Tags        string `xml:"Tags"`
		Characters  string `xml:"Characters"`
		LanguageISO string `xml:"LanguageISO"`
		Format      string `xml:"Format"`
		Writer      string `xml:"Writer"`
		Publisher   string `xml:"Publisher"`
	}
	if err := xml.Unmarshal(info, &ci); err != nil {
		t.Fatalf("%v\n%s", err, info)
	}
	if ci.Title != "english name" || ci.Web != "https://site.example/g/535147/" || ci.PageCount != 2 {
		t.Errorf("ComicInfo: %+v", ci)
	}
	if ci.Tags != "tag 1, tag 3" || ci.Characters != "character 1, alice" ||
		ci.LanguageISO != "ja" || ci.Format != "doujinshi" ||
		ci.Writer != "artist 1" || ci.Publisher != "" {
		t.Errorf("ComicInfo теги: %+v", ci)
	}
	// после перечитывания архива теги видны, включая alice и без tag 2
	if !after.HasTag(tag("character", "alice")) || after.HasTag(tag("tag", "tag 2")) {
		t.Errorf("теги после перечитывания: %v", after.Tags)
	}
}

func TestRewriteCreatesMetadataFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plain.cbz")
	writeZip(t, path, zipFile{"1.jpg", []byte("one")}, zipFile{"2.jpg", []byte("two")})
	m := Metadata{
		Title:     "Plain Title",
		Tags:      []model.Tag{tag("character", "Alice"), tag("tag", "x")},
		SourceURL: "https://site.example/g/9/",
		PageCount: 2,
	}
	if err := withFSWriter(t, storage.NewFS(dir), "plain.cbz", m); err != nil {
		t.Fatal(err)
	}
	files := readZip(t, path)
	if _, ok := files["meta.json"]; !ok {
		t.Fatalf("meta.json не создан: %v", entryNames(t, path))
	}
	if _, ok := files["ComicInfo.xml"]; !ok {
		t.Fatalf("ComicInfo.xml не создан: %v", entryNames(t, path))
	}
	g := readGallery(t, dir, "plain.cbz")
	if g.Title != "Plain Title" || !g.HasMeta || !g.HasTag(tag("character", "alice")) || !g.HasTag(tag("tag", "x")) {
		t.Errorf("галерея после перепаковки: title=%q meta=%v tags=%v", g.Title, g.HasMeta, g.Tags)
	}
	if len(g.Pages) != 2 || !bytes.Equal(files["1.jpg"], []byte("one")) || !bytes.Equal(files["2.jpg"], []byte("two")) {
		t.Errorf("страницы изменены")
	}
}

func TestRewritePreservesComicInfoNameAndCase(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "case.cbz")
	writeZip(t, path,
		zipFile{"1.jpg", []byte("page")},
		zipFile{"sub/meta.json", []byte(`{"id":7,"tags":[]}`)},
		zipFile{"comicinfo.XML", []byte(`<ComicInfo><Title>old</Title></ComicInfo>`)},
	)
	m := Metadata{Title: "New", Tags: []model.Tag{tag("tag", "t")}, PageCount: 1}
	if err := withFSWriter(t, storage.NewFS(dir), "case.cbz", m); err != nil {
		t.Fatal(err)
	}
	names := entryNames(t, path)
	if !slices.Contains(names, "comicinfo.XML") {
		t.Errorf("имя ComicInfo не сохранено: %v", names)
	}
	if slices.Contains(names, "ComicInfo.xml") {
		t.Errorf("добавлен дубликат ComicInfo.xml: %v", names)
	}
	if !slices.Contains(names, "sub/meta.json") || slices.Contains(names, "meta.json") {
		t.Errorf("meta.json переехал: %v", names)
	}
	files := readZip(t, path)
	if !strings.Contains(string(files["comicinfo.XML"]), "<Title>New</Title>") {
		t.Errorf("ComicInfo не заменён: %s", files["comicinfo.XML"])
	}
	var meta map[string]json.RawMessage
	if err := json.Unmarshal(files["sub/meta.json"], &meta); err != nil {
		t.Fatal(err)
	}
	if string(meta["id"]) != "7" || !strings.Contains(string(meta["tags"]), `"name":"t"`) {
		t.Errorf("meta.json: %s", files["sub/meta.json"])
	}
}

func TestRewriteFailureKeepsOriginal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "broken.cbz")
	writeZip(t, path, zipFile{"1.jpg", []byte("page")}, zipFile{"meta.json", []byte("{broken")})
	orig, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	err = withFSWriter(t, storage.NewFS(dir), "broken.cbz", Metadata{Title: "T", Tags: []model.Tag{tag("tag", "x")}})
	if err == nil {
		t.Fatal("ожидалась ошибка из-за повреждённого meta.json")
	}
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, orig) {
		t.Fatal("оригинал изменён при неудачной перепаковке")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("временные файлы остались: %v", entries)
	}
}

type failWriter struct{}

func (w *failWriter) Write(p []byte) (int, error) {
	return 0, errors.New("disk full")
}

func TestRewriteWriteError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.cbz")
	writeZip(t, path, zipFile{"1.jpg", []byte("page")})
	st := storage.NewFS(dir)
	f, err := st.Open("a.cbz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	y := tag("tag", "x")
	err = Rewrite(&failWriter{}, f, Metadata{Title: "T", Tags: []model.Tag{y}})
	if err == nil {
		t.Fatal("ожидалась ошибка записи")
	}
}
