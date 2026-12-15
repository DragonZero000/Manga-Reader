package ui

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"mangareader/internal/app"
	"mangareader/internal/i18n"
	"mangareader/internal/library"
	"mangareader/internal/model"
	"mangareader/internal/search"
	"mangareader/internal/storage"
	"mangareader/internal/userdata"
)

type chooseCall struct {
	title, text string
	options     []string
	cb          func(int)
}

type shareEnv struct {
	t        *testing.T
	s        *Shell
	dir      string
	pump     func()
	chooses  []chooseCall
	confirms []confirmCall
	orig     chan model.Key
	temp     chan model.Key
	text     chan [2]string
	shareErr error
	g        model.Gallery
}

func newShareEnv(t *testing.T, edits bool) *shareEnv {
	t.Helper()
	a := test.NewTempApp(t)
	dir := t.TempDir()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "example.zip"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "example.zip"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	store, _, err := userdata.Open(filepath.Join(t.TempDir(), userdata.FileName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	idx := search.NewMemIndex()
	src := library.NewDirSource(dir, idx)
	svc := app.NewForTestWithUserData(src, idx, storage.NewMemSettings(), store)
	if _, err := src.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if edits {
		if _, err := svc.EditTags(model.LocalKey("example.zip"), app.TagOp{Kind: app.TagAdd, Tag: model.NewTag("character", "alice")}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.EditTags(model.LocalKey("example.zip"), app.TagOp{Kind: app.TagHide, Tag: model.NewTag("tag", "tag 2")}); err != nil {
			t.Fatal(err)
		}
	}
	e := &shareEnv{t: t, dir: dir, orig: make(chan model.Key, 8), temp: make(chan model.Key, 8), text: make(chan [2]string, 8)}
	s := NewShell(a, svc)
	q := make(chan func(), 4096)
	do := func(f func()) { q <- f }
	e.s = s
	e.s.do = do
	e.s.Toast.do = do
	e.s.Details.SetDispatcher(func(func()) {})
	e.s.Reader.SetDispatcher(func(func()) {})
	e.s.Library().SetDispatcher(do)
	e.s.Search().SetDispatcher(do)
	e.s.confirm = func(title, text, button string, cb func(bool)) {
		e.confirms = append(e.confirms, confirmCall{title, text, button, cb})
	}
	e.s.choose = func(title, text string, options []string, cb func(int)) {
		e.chooses = append(e.chooses, chooseCall{title, text, options, cb})
	}
	e.s.shareOriginal = func(k model.Key) error { e.orig <- k; return e.shareErr }
	e.s.shareTemp = func(k model.Key) error { e.temp <- k; return e.shareErr }
	e.s.shareText = func(subject, text string) error { e.text <- [2]string{subject, text}; return e.shareErr }
	e.pump = func() {
		for {
			select {
			case f := <-q:
				f()
			default:
				return
			}
		}
	}
	e.g, _ = src.Get(model.LocalKey("example.zip"))
	e.s.Library().Refresh()
	waitUI(t, e.pump, "список библиотеки", func() bool { return len(e.s.Library().Galleries()) == 1 })
	return e
}

func waitChan[T any](t *testing.T, pump func(), what string, ch <-chan T) T {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		pump()
		select {
		case v := <-ch:
			return v
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("не дождались: %s", what)
	var zero T
	return zero
}

func TestCanFixatePredicate(t *testing.T) {
	s := &Shell{}
	edited := func(name string) model.Gallery {
		return model.Gallery{Key: model.LocalKey(name), Custom: []model.Tag{model.NewTag("tag", "x")}}
	}
	// любой формат с правкой тегов: пункт показывается, выполнимость
	// проверяется при выборе (см. TestFixateNotZipShowsMessage)
	for _, name := range []string{"a.cbz", "a.CBZ", "a.zip", "a.cbr", "a.rar", "a.7z", "a.cb7"} {
		if !s.canFixate(edited(name)) {
			t.Errorf("%s с правкой тегов: «Зафиксировать…» должен быть доступен", name)
		}
	}
	if s.canFixate(model.Gallery{Key: model.LocalKey("a.cbz")}) {
		t.Error("без своих и скрытых тегов «Зафиксировать…» недоступна")
	}
	hidden := model.Gallery{Key: model.LocalKey("a.cbz"), Hidden: []model.Tag{model.NewTag("tag", "x")}}
	if !s.canFixate(hidden) {
		t.Error("скрытый тег должен разрешать фиксацию")
	}
}

func TestFixateNotZipShowsMessage(t *testing.T) {
	e := newShareEnv(t, true)
	g := e.g
	g.Key = model.LocalKey("example.cbr")
	var infoTitle, infoText string
	prev := showInfo
	showInfo = func(title, text string, _ fyne.Window) {
		infoTitle, infoText = title, text
	}
	t.Cleanup(func() { showInfo = prev })
	e.s.Fixate(g)
	e.pump()
	if infoTitle != i18n.T("actions.fixate.title") || infoText != i18n.T("error.not_zip_family") {
		t.Fatalf("сообщение не показано: %q / %q", infoTitle, infoText)
	}
	if len(e.confirms) != 0 {
		t.Fatal("показан диалог подтверждения для не-ZIP архива")
	}
}

func TestShareArchiveWithoutEditsTransfersImmediately(t *testing.T) {
	e := newShareEnv(t, false)
	e.s.ShareArchive(e.g)
	if len(e.chooses) != 0 {
		t.Fatalf("без правок показан диалог: %+v", e.chooses)
	}
	if k := waitChan(t, e.pump, "передача оригинала", e.orig); k != e.g.Key {
		t.Errorf("передан %v", k)
	}
	waitUI(t, e.pump, "toast", func() bool {
		return e.s.Toast.label.Text == i18n.T("actions.share_archive.copied")
	})
}

func TestShareArchiveDialogOriginal(t *testing.T) {
	e := newShareEnv(t, true)
	e.s.ShareArchive(e.g)
	if len(e.chooses) != 1 {
		t.Fatalf("диалогов %d", len(e.chooses))
	}
	c := e.chooses[0]
	wantOpts := []string{i18n.T("actions.share_archive.original"), i18n.T("actions.share_archive.custom")}
	if len(c.options) != 2 || c.options[0] != wantOpts[0] || c.options[1] != wantOpts[1] {
		t.Fatalf("варианты: %v", c.options)
	}
	c.cb(0)
	if k := waitChan(t, e.pump, "оригинал", e.orig); k != e.g.Key {
		t.Errorf("передан %v", k)
	}
	if len(e.chooses) != 1 {
		t.Errorf("лишний диалог: %+v", e.chooses)
	}
	// скрытый тег остался скрытым
	if g, _ := e.s.svc.Library.Get(e.g.Key); len(g.Hidden) != 1 || len(g.Custom) != 1 {
		t.Errorf("правки тегов изменились: %+v %+v", g.Custom, g.Hidden)
	}
}

func TestShareArchiveDialogCancel(t *testing.T) {
	e := newShareEnv(t, true)
	e.s.ShareArchive(e.g)
	e.chooses[0].cb(-1)
	e.pump()
	select {
	case k := <-e.orig:
		t.Fatalf("после отмены передан %v", k)
	default:
	}
	select {
	case k := <-e.temp:
		t.Fatalf("после отмены создана копия для %v", k)
	default:
	}
}

func TestShareArchiveUserVersionTempCopy(t *testing.T) {
	e := newShareEnv(t, true)
	e.s.ShareArchive(e.g)
	e.chooses[0].cb(1)
	if len(e.chooses) != 2 {
		t.Fatalf("диалогов %d", len(e.chooses))
	}
	opts := e.chooses[1].options
	if len(opts) != 2 || opts[0] != i18n.T("actions.share_custom.fixate") || opts[1] != i18n.T("actions.share_custom.temp_copy") {
		t.Fatalf("варианты пользовательской версии: %v", opts)
	}
	e.chooses[1].cb(1)
	if k := waitChan(t, e.pump, "временная копия", e.temp); k != e.g.Key {
		t.Errorf("копия для %v", k)
	}
	if len(e.confirms) != 0 {
		t.Errorf("не ожидалось подтверждение фиксации: %+v", e.confirms)
	}
	waitUI(t, e.pump, "toast", func() bool {
		return e.s.Toast.label.Text == i18n.T("actions.share_archive.copied")
	})
}

func TestShareArchiveUserVersionFixate(t *testing.T) {
	e := newShareEnv(t, true)
	e.s.Details.Open(e.g)
	e.s.Library().Refresh()
	waitUI(t, e.pump, "сетка", func() bool { return len(e.s.Library().Galleries()) == 1 })
	e.s.ShareArchive(e.g)
	e.chooses[0].cb(1)
	e.chooses[1].cb(0)
	if len(e.confirms) != 1 {
		t.Fatalf("подтверждений %d", len(e.confirms))
	}
	if !strings.Contains(e.confirms[0].text, i18n.T("actions.fixate.warning")) {
		t.Errorf("текст подтверждения: %q", e.confirms[0].text)
	}
	e.confirms[0].cb(true)
	waitUI(t, e.pump, "фиксация", func() bool {
		select {
		case <-e.orig:
			return true
		default:
			return false
		}
	})
	g, _ := e.s.svc.Library.Get(e.g.Key)
	if len(g.Custom) != 0 || len(g.Hidden) != 0 || !g.HasTag(model.NewTag("character", "alice")) {
		t.Fatalf("галерея после фиксации: custom=%v hidden=%v tags=%v", g.Custom, g.Hidden, g.Tags)
	}
	dg := e.s.Details.Gallery()
	if dg.Key != g.Key || len(dg.Custom) != 0 || !dg.HasTag(model.NewTag("character", "alice")) {
		t.Errorf("страница произведения не обновлена: %+v", dg)
	}
	grid := e.s.Library().Galleries()
	if len(grid) != 1 || len(grid[0].Custom) != 0 || !grid[0].HasTag(model.NewTag("character", "alice")) {
		t.Errorf("сетка не обновлена: %+v", grid)
	}
}

func TestShareArchiveErrorToast(t *testing.T) {
	e := newShareEnv(t, false)
	e.shareErr = app.ErrFileMissing
	e.s.ShareArchive(e.g)
	_ = waitChan(t, e.pump, "ошибка передачи", e.orig)
	waitUI(t, e.pump, "toast ошибки", func() bool {
		return strings.Contains(e.s.Toast.label.Text, i18n.T("error.file_missing"))
	})
}

func TestFixateDialogAndUpdate(t *testing.T) {
	e := newShareEnv(t, true)
	e.s.Details.Open(e.g)
	e.s.Fixate(e.g)
	if len(e.confirms) != 1 {
		t.Fatalf("подтверждений %d", len(e.confirms))
	}
	c := e.confirms[0]
	if c.title != i18n.T("actions.fixate.title") || c.button != i18n.T("actions.fixate.button") {
		t.Errorf("диалог: %+v", c)
	}
	if !strings.Contains(c.text, i18n.T("actions.fixate.warning")) {
		t.Errorf("нет предупреждения: %q", c.text)
	}
	// отмена ничего не меняет
	c.cb(false)
	e.pump()
	if g, _ := e.s.svc.Library.Get(e.g.Key); len(g.Custom) != 1 || len(g.Hidden) != 1 {
		t.Fatalf("после отмены правки изменились: %+v %+v", g.Custom, g.Hidden)
	}

	e.s.Fixate(e.g)
	e.confirms[1].cb(true)
	waitUI(t, e.pump, "фиксация", func() bool {
		g, ok := e.s.svc.Library.Get(e.g.Key)
		return ok && len(g.Custom) == 0 && len(g.Hidden) == 0 && g.HasTag(model.NewTag("character", "alice"))
	})
	waitUI(t, e.pump, "toast", func() bool { return e.s.Toast.label.Text == i18n.T("actions.fixate.done") })
	dg := e.s.Details.Gallery()
	if !dg.HasTag(model.NewTag("character", "alice")) || len(dg.Custom) != 0 {
		t.Errorf("страница произведения: %+v", dg)
	}
	grid := e.s.Library().Galleries()
	if len(grid) != 1 || !grid[0].HasTag(model.NewTag("character", "alice")) || len(grid[0].Hidden) != 0 {
		t.Errorf("сетка: %+v", grid)
	}
}

func TestFixateInUseShowsMessage(t *testing.T) {
	e := newShareEnv(t, true)
	e.s.Details.Open(e.g)
	e.s.Reader.Open(e.g)
	before, _ := os.ReadFile(filepath.Join(e.dir, "example.zip"))
	e.s.Fixate(e.g)
	e.pump()
	if got := e.s.Toast.label.Text; got != i18n.T("actions.fixate.in_use") {
		t.Fatalf("toast %q", got)
	}
	if len(e.confirms) != 0 {
		t.Fatal("показан диалог подтверждения открытого произведения")
	}
	after, _ := os.ReadFile(filepath.Join(e.dir, "example.zip"))
	if !bytes.Equal(before, after) {
		t.Fatal("файл изменился")
	}
}

// Архив со ссылкой источника для проверки «Поделиться ссылкой».
func archiveWithURL(t *testing.T, dir, url string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	meta := map[string]any{
		"title": map[string]string{"english": "Linked"},
		"url":   url,
		"tags":  []any{},
	}
	mb, _ := json.Marshal(meta)
	for name, data := range map[string][]byte{
		"1.png":     []byte("\x89PNG\r\n\x1a\n"),
		"meta.json": mb,
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(data)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "linked.zip"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestShareLinkWindowsClipboard(t *testing.T) {
	a := test.NewTempApp(t)
	dir := t.TempDir()
	archiveWithURL(t, dir, "https://site.example/g/535147/")
	idx := search.NewMemIndex()
	src := library.NewDirSource(dir, idx)
	if _, err := src.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := NewShell(a, app.NewForTest(src, idx, storage.NewMemSettings()))
	q := make(chan func(), 1024)
	do := func(f func()) { q <- f }
	s.do, s.Toast.do = do, do
	s.Details.SetDispatcher(func(func()) {})
	s.Reader.SetDispatcher(func(func()) {})
	pump := func() {
		for {
			select {
			case f := <-q:
				f()
			default:
				return
			}
		}
	}
	g, ok := src.Get(model.LocalKey("linked.zip"))
	if !ok {
		t.Fatal("нет галереи")
	}
	if g.SourceURL != "https://site.example/g/535147/" {
		t.Fatalf("SourceURL = %q", g.SourceURL)
	}
	s.ShareLink(g)
	pump()
	if got := a.Clipboard().Content(); got != "https://site.example/g/535147/" {
		t.Fatalf("буфер обмена %q", got)
	}
	if got := s.Toast.label.Text; got != i18n.T("actions.share_link.copied") {
		t.Fatalf("toast %q", got)
	}
}
