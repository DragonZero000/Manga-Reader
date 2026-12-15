package ui

import (
	"context"
	"errors"
	"path"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"mangareader/internal/app"
	"mangareader/internal/i18n"
	"mangareader/internal/model"
	"mangareader/internal/share"
	"mangareader/internal/storage"
	"mangareader/internal/ui/screens"
)

// showChoice показывает диалог выбора варианта: кнопки options по порядку и
// «Отмена» (cb(-1)). Закрытие диалога без выбора ничего не делает.
func showChoice(title, text string, options []string, cb func(int), win fyne.Window) {
	var d *dialog.CustomDialog
	lbl := widget.NewLabel(text)
	lbl.Wrapping = fyne.TextWrapWord
	box := container.NewVBox(lbl)
	for i, opt := range options {
		i := i
		b := widget.NewButton(opt, func() {
			if d != nil {
				d.Hide()
			}
			if cb != nil {
				cb(i)
			}
		})
		box.Add(b)
	}
	cancel := widget.NewButton(i18n.T("dialog.cancel"), func() {
		if d != nil {
			d.Hide()
		}
		if cb != nil {
			cb(-1)
		}
	})
	box.Add(cancel)
	d = dialog.NewCustomWithoutButtons(title, box, win)
	d.Show()
}

// showInfo показывает информационное сообщение; подменяется в тестах.
var showInfo = dialog.ShowInformation

// hasTagEdits сообщает, есть ли у произведения свои или скрытые теги.
func hasTagEdits(g model.Gallery) bool { return len(g.Custom) > 0 || len(g.Hidden) > 0 }

// canFixate — пункт «Зафиксировать…» доступен при наличии своих или скрытых
// тегов, независимо от формата архива; для не-ZIP форматов при выборе
// показывается сообщение (см. startFixate), выполнение — только для ZIP/CBZ.
func (s *Shell) canFixate(g model.Gallery) bool { return hasTagEdits(g) }

// isZipExt — расширение ZIP-семейства (для показа сообщения до действия;
// сервис дополнительно проверяет содержимое архива).
func isZipExt(id string) bool {
	switch strings.ToLower(path.Ext(id)) {
	case ".zip", ".cbz":
		return true
	}
	return false
}

// latest — свежая галерея из источника (с текущим наложением тегов).
func (s *Shell) latest(g model.Gallery) model.Gallery {
	if cur, ok := s.svc.Library.Get(g.Key); ok {
		return cur
	}
	return g
}

// ShareArchive — «Поделиться архивом»: без правок тегов — сразу оригинал;
// с правками — выбор «Оригинал / Пользовательская версия».
func (s *Shell) ShareArchive(g model.Gallery) {
	g = s.latest(g)
	if !hasTagEdits(g) {
		s.shareOriginalArchive(g)
		return
	}
	text := g.Title + "\n" + g.Key.ID + "\n\n" + i18n.T("actions.share_archive.choose")
	s.choose(i18n.T("actions.share_archive.title"), text,
		[]string{i18n.T("actions.share_archive.original"), i18n.T("actions.share_archive.custom")},
		func(choice int) {
			switch choice {
			case 0:
				s.shareOriginalArchive(g)
			case 1:
				s.chooseCustomVersion(g)
			}
		})
}

// chooseCustomVersion — «Зафиксировать в оригинал» или «Временная копия…».
func (s *Shell) chooseCustomVersion(g model.Gallery) {
	text := g.Title + "\n" + g.Key.ID + "\n\n" + i18n.T("actions.share_custom.text")
	s.choose(i18n.T("actions.share_custom.title"), text,
		[]string{i18n.T("actions.share_custom.fixate"), i18n.T("actions.share_custom.temp_copy")},
		func(choice int) {
			switch choice {
			case 0:
				s.startFixate(g, func(updated model.Gallery) { s.shareOriginalArchive(updated) })
			case 1:
				s.shareTempArchive(g)
			}
		})
}

func (s *Shell) shareOriginalArchive(g model.Gallery) {
	k := g.Key
	go func() {
		err := s.doShareOriginal(k)
		s.do(func() {
			if err != nil {
				s.Toast.Show(i18n.T("actions.share_archive.failed", "Error", screens.ErrorText(err)))
				return
			}
			s.Toast.Show(shareArchiveDoneText())
		})
	}()
}

func (s *Shell) shareTempArchive(g model.Gallery) {
	k := g.Key
	go func() {
		err := s.doShareTemp(k)
		s.do(func() {
			if err != nil {
				s.Toast.Show(i18n.T("actions.share_archive.failed", "Error", screens.ErrorText(err)))
				return
			}
			s.Toast.Show(shareArchiveDoneText())
		})
	}()
}

func shareArchiveDoneText() string {
	if storage.CanReveal {
		return i18n.T("actions.share_archive.copied")
	}
	// Android: выбор приложений открыт, момент передачи получателю неизвестен
	return i18n.T("actions.share_archive.opened")
}

func (s *Shell) doShareOriginal(k model.Key) error {
	if s.shareOriginal != nil {
		return s.shareOriginal(k)
	}
	return s.svc.ShareOriginalArchive(k)
}

func (s *Shell) doShareTemp(k model.Key) error {
	if s.shareTemp != nil {
		return s.shareTemp(k)
	}
	return s.svc.ShareTempArchive(k)
}

// Fixate — «Зафиксировать…»: подтверждение и фиксация тегов в архив.
func (s *Shell) Fixate(g model.Gallery) {
	g = s.latest(g)
	s.startFixate(g, nil)
}

// startFixate проверяет открытость в читалке и доступ на запись, спрашивает
// подтверждение и запускает фиксацию; onDone вызывается в UI-потоке после
// успеха.
func (s *Shell) startFixate(g model.Gallery, onDone func(model.Gallery)) {
	if s.inUse(g.Key) {
		s.Toast.Show(i18n.T("actions.fixate.in_use"))
		return
	}
	if !isZipExt(g.Key.ID) {
		// не-ZIP формат: сообщение без действия (выборщик неактивных пунктов
		// в Fyne не имеет подсказок, поэтому подсказка — сообщением)
		showInfo(i18n.T("actions.fixate.title"), i18n.T("error.not_zip_family"), s.Window)
		return
	}
	if s.needsWriteAccess() {
		s.askWriteAccess()
		return
	}
	text := g.Title + "\n" + g.Key.ID + "\n\n" + i18n.T("actions.fixate.warning")
	s.confirm(i18n.T("actions.fixate.title"), text, i18n.T("actions.fixate.button"), func(ok bool) {
		if !ok {
			return
		}
		s.doFixate(g, onDone)
	})
}

func (s *Shell) doFixate(g model.Gallery, onDone func(model.Gallery)) {
	go func() {
		// открытость в читалке проверена на UI-потоке (startFixate)
		updated, err := s.svc.Fixate(context.Background(), g.Key, false)
		s.do(func() {
			if err != nil {
				s.Toast.Show(fixateErrorText(err))
				return
			}
			s.applyFixated(updated)
			s.Toast.Show(i18n.T("actions.fixate.done"))
			if onDone != nil {
				onDone(updated)
			}
		})
	}()
}

// applyFixated обновляет сетку и открытую страницу произведения после
// успешной фиксации (пересканирование уже выполнено сервисом). Вызывать из
// UI-потока.
func (s *Shell) applyFixated(g model.Gallery) {
	s.library.Update(g)
	if s.Details.Visible() && s.Details.Gallery().Key == g.Key {
		s.Details.Update(g)
	}
	s.libraryChanged()
}

func fixateErrorText(err error) string {
	if errors.Is(err, app.ErrWorkInUse) {
		return i18n.T("actions.fixate.in_use")
	}
	return i18n.T("actions.fixate.failed", "Error", screens.ErrorText(err))
}

// ShareLink — «Поделиться ссылкой»: Windows — буфер обмена и toast, Android —
// системный выбор приложений (ShareText).
func (s *Shell) ShareLink(g model.Gallery) {
	g = s.latest(g)
	if g.SourceURL == "" {
		return
	}
	url := g.SourceURL
	if storage.CanReveal {
		fyne.CurrentApp().Clipboard().SetContent(url)
		s.Toast.Show(i18n.T("actions.share_link.copied"))
		return
	}
	title := g.Title
	go func() {
		err := s.doShareText(title, url)
		if err != nil {
			s.do(func() {
				s.Toast.Show(i18n.T("actions.share_link.failed", "Error", screens.ErrorText(err)))
			})
		}
	}()
}

func (s *Shell) doShareText(subject, text string) error {
	if s.shareText != nil {
		return s.shareText(subject, text)
	}
	return share.ShareText(subject, text)
}
