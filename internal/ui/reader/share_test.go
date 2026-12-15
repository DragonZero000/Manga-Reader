package reader

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"mangareader/internal/i18n"
	"mangareader/internal/library"
	"mangareader/internal/model"
	"mangareader/internal/storage"
)

// setupPages — читалка над архивом из двух PNG разного размера (10×20 и 30×40):
// по размеру переданного изображения видно, какая страница ушла.
func setupSharePages(t *testing.T) (*Reader, model.Gallery, <-chan string) {
	t.Helper()
	a := test.NewTempApp(t)
	dir := t.TempDir()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, data := range []struct {
		name string
		w, h int
	}{{"1.png", 10, 20}, {"2.png", 30, 40}} {
		var img bytes.Buffer
		if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, data.w, data.h))); err != nil {
			t.Fatal(err)
		}
		w, err := zw.Create(data.name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(img.Bytes())
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pages.zip"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	src := library.NewDirSource(dir, nil)
	if _, err := src.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	g, ok := src.Get(model.LocalKey("pages.zip"))
	if !ok {
		t.Fatal("нет галереи")
	}
	w := a.NewWindow("t")
	notes := make(chan string, 4)
	r := New(a, w, src, storage.NewMemSettings(), func(s string) { notes <- s })
	q := make(chan func(), 1024)
	queues[r] = q
	r.do = func(f func()) { q <- f }
	w.SetContent(container.NewStack(widget.NewLabel("tabs"), r.Layer()))
	w.Resize(fyne.NewSize(600, 800))
	return r, g, notes
}

func captureShared(t *testing.T, r *Reader, trigger func()) image.Image {
	t.Helper()
	shared := make(chan image.Image, 1)
	prev := shareImageFunc
	shareImageFunc = func(img image.Image) error {
		shared <- img
		return nil
	}
	t.Cleanup(func() { shareImageFunc = prev })
	trigger()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		pump(r)
		select {
		case img := <-shared:
			return img
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("изображение не передано")
	return nil
}

func TestSharePagePaged(t *testing.T) {
	r, g, _ := setupSharePages(t)
	r.setMode(ModePaged)
	r.Open(g)
	eventually(t, r, "загрузка страницы", func() bool { return r.paged.img.Image != nil })

	img := captureShared(t, r, func() { test.Tap(r.ShareButton()) })
	if b := img.Bounds(); b.Dx() != 10 || b.Dy() != 20 {
		t.Fatalf("страница 1: %v", b)
	}

	r.goTo(1)
	eventually(t, r, "переход на страницу 2", func() bool { return r.cur == 1 })
	img = captureShared(t, r, func() { r.ShareButton().OnTapped() })
	if b := img.Bounds(); b.Dx() != 30 || b.Dy() != 40 {
		t.Fatalf("страница 2 (исходное разрешение): %v", b)
	}
}

func TestSharePageStrip(t *testing.T) {
	r, g, _ := setupSharePages(t)
	r.setMode(ModeStrip)
	r.Open(g)
	eventually(t, r, "раскладка ленты", func() bool { return r.strip.ready })
	r.goTo(1)
	eventually(t, r, "верхняя страница ленты", func() bool { return r.cur == 1 })
	img := captureShared(t, r, func() { r.ShareButton().OnTapped() })
	if b := img.Bounds(); b.Dx() != 30 || b.Dy() != 40 {
		t.Fatalf("страница 2: %v", b)
	}
}

func TestSharePageFailureToast(t *testing.T) {
	r, g, notes := setupSharePages(t)
	r.Open(g)
	eventually(t, r, "открытие", func() bool { return r.visible })
	prev := shareImageFunc
	shareImageFunc = func(image.Image) error { return errors.New("boom") }
	t.Cleanup(func() { shareImageFunc = prev })
	r.ShareButton().OnTapped()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		pump(r)
		select {
		case note := <-notes:
			if want := i18n.T("reader.share_failed", "Error", "boom"); note != want {
				t.Fatalf("toast %q, ожидалось %q", note, want)
			}
			return
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("toast об ошибке не показан")
}
