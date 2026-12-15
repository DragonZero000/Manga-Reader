package reader

import (
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"fyne.io/fyne/v2/widget"
	_ "golang.org/x/image/webp"

	"mangareader/internal/i18n"
	"mangareader/internal/library"
	"mangareader/internal/model"
	"mangareader/internal/share"
	"mangareader/internal/ui/screens"
)

// shareImageFunc копирует/передаёт изображение страницы; подменяется в тестах.
var shareImageFunc = share.ShareImage

// ShareButton — кнопка «Поделиться страницей» на панели (для тестов).
func (r *Reader) ShareButton() *widget.Button { return r.panel.shareBtn }

// sharePage передаёт текущую страницу (в ленте — верхнюю видимую, она же
// номер на панели) в исходном разрешении из архива: декодирование и
// платформенная передача — в фоне, ошибка — toast.
func (r *Reader) sharePage() {
	if !r.visible || r.cur < 0 || r.cur >= len(r.g.Pages) {
		return
	}
	g, page := r.g, r.cur
	name := g.Pages[page].Name
	go func() {
		img, err := decodeFullPage(r.src, g.Key, name)
		if err == nil {
			err = shareImageFunc(img)
		}
		if err != nil {
			r.do(func() {
				r.notify(i18n.T("reader.share_failed", "Error", screens.ErrorText(err)))
			})
		}
	}()
}

// decodeFullPage читает и декодирует страницу из архива без уменьшения.
func decodeFullPage(src *library.Source, k model.Key, page string) (image.Image, error) {
	rc, err := src.OpenPage(k, page)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	img, _, err := image.Decode(rc)
	if err != nil {
		return nil, fmt.Errorf("decoding %q: %w", page, err)
	}
	return img, nil
}
