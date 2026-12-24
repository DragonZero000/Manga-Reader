package screens

import (
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"mangareader/internal/app"
	"mangareader/internal/browser"
	"mangareader/internal/i18n"
	"mangareader/internal/library"
	"mangareader/internal/model"
	"mangareader/internal/storage"
)

func newTestSettings(t *testing.T, st storage.Settings) *Settings {
	t.Helper()
	a := test.NewTempApp(t)
	svc := app.NewForTest(library.NewDirSource(t.TempDir(), nil), nil, st)
	return NewSettings(a, a.NewWindow("t"), svc, func(string) {}, nil, nil, nil, nil, nil)
}

// phoneWidth — ширина узкого телефона: экран настроек не должен быть шире,
// иначе текст справа обрезается.
const phoneWidth = 320

// Экран настроек на телефоне (со всеми разделами Android) не шире узкого
// телефона: заголовки и подзаголовки разделов не переносятся.
func TestSettingsFitPhoneWidth(t *testing.T) {
	oldMobile, oldDisplay := isMobile, displaySupported
	isMobile, displaySupported = func() bool { return true }, true
	t.Cleanup(func() { isMobile, displaySupported = oldMobile, oldDisplay })
	a := test.NewTempApp(t)
	svc := app.NewForTest(library.NewDirSource(t.TempDir(), nil), nil, storage.NewMemSettings())
	svc.CanChooseFolder, svc.MobileBrowser = true, true
	s := NewSettings(a, a.NewWindow("t"), svc, func(string) {}, func() {}, nil, nil, nil, nil)
	if w := s.Content().MinSize().Width; w > phoneWidth {
		t.Fatalf("минимальная ширина экрана настроек %.0f > %d", w, phoneWidth)
	}
}

// Выбор языка сохраняется, подсказка о перезапуске — на выбранном языке;
// возврат к языку запуска её скрывает.
func TestLanguageSetting(t *testing.T) {
	st := storage.NewMemSettings()
	s := newTestSettings(t, st)
	if s.LanguageHint() != "" {
		t.Fatal("до выбора подсказки быть не должно")
	}
	s.SelectLanguage("en")
	if got := app.UILanguage(st); got != "en" {
		t.Fatalf("сохранено %q", got)
	}
	if got := s.LanguageHint(); got != "The language will change after the app restarts." {
		t.Fatalf("подсказка %q", got)
	}
	s.SelectLanguage("ru")
	if got := s.LanguageHint(); got != "Язык изменится после перезапуска приложения." {
		t.Fatalf("подсказка %q", got)
	}
	s.SelectLanguage(i18n.Auto)
	if app.UILanguage(st) != i18n.Auto || s.LanguageHint() != "" {
		t.Fatalf("возврат к «Системный»: %q, подсказка %q", app.UILanguage(st), s.LanguageHint())
	}
}

// Галочка «Показывать раздел» статистики читает настройку при создании, а
// колбэк получает новое состояние.
func TestStatsToggleSetting(t *testing.T) {
	st := storage.NewMemSettings()
	a := test.NewTempApp(t)
	svc := app.NewForTest(library.NewDirSource(t.TempDir(), nil), nil, st)
	var got []bool
	mk := func() *Settings {
		return NewSettings(a, a.NewWindow("t"), svc, func(string) {}, nil, nil, nil, nil,
			func(on bool) { got = append(got, on) })
	}
	s := mk()
	if !s.StatsCheck().Checked {
		t.Fatal("по умолчанию раздел статистики должен быть включён")
	}
	if len(got) != 0 {
		t.Fatalf("создание экрана вызвало колбэк: %v", got)
	}
	s.StatsCheck().SetChecked(false)
	s.StatsCheck().SetChecked(true)
	if len(got) != 2 || got[0] || !got[1] {
		t.Fatalf("колбэк получил %v, ожидалось [false true]", got)
	}

	app.SetStatsEnabled(st, false)
	if mk().StatsCheck().Checked {
		t.Fatal("выключенная настройка не отразилась в галочке")
	}
	app.SetStatsEnabled(st, true)
	if !mk().StatsCheck().Checked {
		t.Fatal("включённая настройка не отразилась в галочке")
	}
}

// Блок «Обозначение наличия» в карточке браузера: значения по умолчанию,
// сохранение изменений сразу и без требования перезапуска браузера.
func TestAvailabilitySettingsCard(t *testing.T) {
	for _, mobile := range []bool{false, true} {
		name := "windows"
		if mobile {
			name = "android"
		}
		t.Run(name, func(t *testing.T) {
			i18n.Init("ru")
			t.Cleanup(func() { i18n.Init("ru") })
			st := storage.NewMemSettings()
			a := test.NewTempApp(t)
			svc := app.NewForTest(library.NewDirSource(t.TempDir(), nil), nil, st)
			if mobile {
				svc.MobileBrowser = true
			} else {
				dir := t.TempDir()
				svc.Browser = browser.New(browser.Options{FirefoxDir: filepath.Join(dir, "none"), ProfileDir: dir, DownloadDir: dir})
			}
			s := NewSettings(a, a.NewWindow("t"), svc, func(string) {}, nil, nil, nil, nil, nil)

			if !s.AvailabilityShowCheck().Checked || !s.AvailabilityCurrentPageCheck().Checked ||
				s.AvailabilityTitleMatchCheck().Checked {
				t.Fatal("дефолты чекбоксов")
			}
			if s.AvailabilityStyleSelect().Selected != i18n.T("browser.availability.style.icon_text") ||
				s.AvailabilityClickSelect().Selected != i18n.T("browser.availability.click.card") ||
				s.AvailabilityBlacklistEntry().Text != "" {
				t.Fatal("дефолты списков и поля")
			}
			if s.BrowserCard() == nil {
				t.Fatal("нет карточки браузера")
			}

			s.AvailabilityShowCheck().SetChecked(false)
			s.AvailabilityStyleSelect().SetSelected(i18n.T("browser.availability.style.icon"))
			s.AvailabilityCurrentPageCheck().SetChecked(false)
			s.AvailabilityTitleMatchCheck().SetChecked(true)
			s.AvailabilityClickSelect().SetSelected(i18n.T("browser.availability.click.app"))
			s.AvailabilityBlacklistEntry().SetText("site.example\nhttps://sub.example.org/x")

			if app.BrowserAvailabilityShow(st) || app.BrowserAvailabilityStyle(st) != app.AvailabilityStyleIcon ||
				app.BrowserAvailabilityCurrentPage(st) || !app.BrowserAvailabilityTitleMatch(st) ||
				app.BrowserAvailabilityClick(st) != app.AvailabilityClickApp ||
				app.BrowserAvailabilityBlacklist(st) != "site.example\nhttps://sub.example.org/x" {
				t.Fatalf("изменения не сохранены: %+v", app.AvailabilitySettings(st))
			}
			// перезапуск экрана: значения из настроек
			s2 := NewSettings(a, a.NewWindow("t"), svc, func(string) {}, nil, nil, nil, nil, nil)
			if s2.AvailabilityShowCheck().Checked || s2.AvailabilityStyleSelect().Selected != i18n.T("browser.availability.style.icon") ||
				s2.AvailabilityCurrentPageCheck().Checked || !s2.AvailabilityTitleMatchCheck().Checked ||
				s2.AvailabilityClickSelect().Selected != i18n.T("browser.availability.click.app") {
				t.Fatal("значения не восстановлены после пересоздания экрана")
			}
		})
	}
}

func TestDisplayCardAbsentWithoutSupport(t *testing.T) {
	old := displaySupported
	displaySupported = false
	t.Cleanup(func() { displaySupported = old })
	if s := newTestSettings(t, storage.NewMemSettings()); s.DisplayCheck() != nil {
		t.Fatal("без поддержки раздела «Экран» быть не должно")
	}
}

func TestDisplayCard(t *testing.T) {
	oldSup, oldSet := displaySupported, setMax60
	var applied []bool
	displaySupported = true
	setMax60 = func(on bool) error { applied = append(applied, on); return nil }
	t.Cleanup(func() { displaySupported, setMax60 = oldSup, oldSet })

	st := storage.NewMemSettings()
	s := newTestSettings(t, st)
	c := s.DisplayCheck()
	if c == nil || c.Checked {
		t.Fatal("по умолчанию «Ограничить 60 Гц» выключено")
	}
	c.SetChecked(true) // как нажатие пользователя
	if st.String(app.KeyDisplayMax60, "") != "1" || len(applied) != 1 || !applied[0] {
		t.Fatalf("включение: настройка %q, применено %v", st.String(app.KeyDisplayMax60, ""), applied)
	}
	// после перезапуска флажок восстанавливается
	if !newTestSettings(t, st).DisplayCheck().Checked {
		t.Fatal("включённый флажок не восстановился")
	}
}

// Библиотека из каталога показывается до сканирования: сетка и счётчик,
// ошибки прошлых запусков — без уведомления о «новых».
func TestLibraryShowCached(t *testing.T) {
	a := test.NewTempApp(t)
	svc := app.NewForTest(library.NewDirSource(t.TempDir(), nil), nil, storage.NewMemSettings())
	var notes []string
	l := quiet(NewLibrary(svc, NewGridMetrics(svc.Settings), func(s string) { notes = append(notes, s) }, &GalleryActions{Open: func(model.Gallery) {}}, nil))
	w := a.NewWindow("t")
	w.SetContent(l.Content())

	l.ShowCached(library.ScanResult{}) // пустой каталог — ничего не меняется
	if l.count.Text == "Галерей: 2" {
		t.Fatal("пустой результат не должен менять экран")
	}
	res := library.ScanResult{
		Galleries: []model.Gallery{galleryOf("a.zip"), galleryOf("b.zip")},
		Errors:    []library.ScanError{{RelPath: "page.html", Err: &library.UnsupportedError{Kind: library.KindHTML}}},
	}
	l.ShowCached(res)
	if l.count.Text != "2 галереи" || len(l.grid.Items()) != 2 || !l.grid.Widget().Visible() {
		t.Fatalf("из каталога: %q, в сетке %d", l.count.Text, len(l.grid.Items()))
	}
	if len(svc.Problems.Items()) != 1 || len(notes) != 0 {
		t.Fatalf("ошибки: %d, уведомления %v", len(svc.Problems.Items()), notes)
	}
}

// Если сканирование успело показать результат раньше, каталог его не
// перезаписывает.
func TestLibraryShowCachedAfterScan(t *testing.T) {
	a := test.NewTempApp(t)
	svc := app.NewForTest(library.NewDirSource(t.TempDir(), nil), nil, storage.NewMemSettings())
	l := NewLibrary(svc, NewGridMetrics(svc.Settings), func(string) {}, &GalleryActions{Open: func(model.Gallery) {}}, nil)
	l.grid.do = func(func()) {} // обложки не нужны: колбэк загрузки не гонится с тестом
	a.NewWindow("t").SetContent(l.Content())
	l.applyScan(library.ScanResult{Galleries: []model.Gallery{galleryOf("fresh.zip")}}, nil)
	l.ShowCached(library.ScanResult{Galleries: []model.Gallery{galleryOf("old1.zip"), galleryOf("old2.zip")}})
	if items := l.grid.Items(); len(items) != 1 || items[0].Key.ID != "fresh.zip" {
		t.Fatalf("каталог перезаписал результат сканирования: %v", items)
	}
}

// На телефоне раздел «Сетка» — «Карточек в ряду»: 3 по умолчанию, выбор
// сохраняется и сообщается колбэком.
func TestGridCardMobile(t *testing.T) {
	setMobile(t, true)
	a := test.NewTempApp(t)
	st := storage.NewMemSettings()
	svc := app.NewForTest(library.NewDirSource(t.TempDir(), nil), nil, st)
	changed := 0
	s := NewSettings(a, a.NewWindow("t"), svc, func(string) {}, nil, nil, nil, func() { changed++ }, nil)
	if got := s.GridLabel(); got != "3" {
		t.Fatalf("по умолчанию %q", got)
	}
	s.SelectGrid("4")
	if app.GridColumns(st) != 4 || changed != 1 {
		t.Fatalf("сохранено %d, колбэков %d", app.GridColumns(st), changed)
	}
	if got := NewSettings(a, a.NewWindow("t"), svc, func(string) {}, nil, nil, nil, nil, nil).GridLabel(); got != "4" {
		t.Fatalf("после перезапуска %q", got)
	}
}

// Срок хранения данных удалённых произведений: по умолчанию «1 месяц»,
// выбор варианта и своё число сохраняются, недопустимое число — ошибка
// в поле и прежнее значение.
func TestRetentionCard(t *testing.T) {
	st := storage.NewMemSettings()
	s := newTestSettings(t, st)
	entry := s.RetentionDaysEntry()
	if got := s.RetentionLabel(); got != "1 месяц" || entry.Visible() {
		t.Fatalf("по умолчанию %q, поле видно: %v", got, entry.Visible())
	}

	s.SelectRetention("1 неделя")
	if d := app.RetentionDays(st); d != 7 {
		t.Fatalf("1 неделя: сохранено %d", d)
	}
	s.SelectRetention("Бессрочно")
	if d := app.RetentionDays(st); d != 0 || st.String(app.KeyRetention, "") != "0" {
		t.Fatalf("бессрочно: сохранено %d", d)
	}

	s.SelectRetention("Своё число дней…")
	if !entry.Visible() {
		t.Fatal("поле своего числа не показано")
	}
	entry.SetText("45") // как ввод пользователя
	if d := app.RetentionDays(st); d != 45 || s.RetentionError() != "" {
		t.Fatalf("своё число: сохранено %d, ошибка %q", d, s.RetentionError())
	}
	for _, bad := range []string{"0", "abc", "36501", "-3"} {
		entry.SetText(bad)
		if d := app.RetentionDays(st); d != 45 {
			t.Fatalf("%q: сохранено %d, должно остаться 45", bad, d)
		}
		if s.RetentionError() == "" || entry.Validate() == nil {
			t.Fatalf("%q: нет ошибки в поле", bad)
		}
	}
	entry.SetText("45")
	if s.RetentionError() != "" {
		t.Fatal("ошибка не скрылась после исправления")
	}

	// сохранённое своё число показывается в поле после перезапуска
	s2 := newTestSettings(t, st)
	if s2.RetentionLabel() != "Своё число дней…" || !s2.RetentionDaysEntry().Visible() || s2.RetentionDaysEntry().Text != "45" {
		t.Fatalf("после перезапуска: %q, поле %q", s2.RetentionLabel(), s2.RetentionDaysEntry().Text)
	}
	// готовый вариант выбирается, если число с ним совпадает
	app.SetRetentionDays(st, 90)
	if got := newTestSettings(t, st).RetentionLabel(); got != "3 месяца" {
		t.Fatalf("90 дней показаны как %q", got)
	}
	s3 := newTestSettings(t, st)
	s3.SelectRetention("1 год")
	if d := app.RetentionDays(st); d != 365 || s3.RetentionDaysEntry().Visible() {
		t.Fatalf("1 год: %d", d)
	}
}

// Раздел срока хранения с полем и ошибкой не шире узкого телефона.
func TestRetentionCardFitsPhoneWidth(t *testing.T) {
	setMobile(t, true)
	st := storage.NewMemSettings()
	s := newTestSettings(t, st)
	s.SelectRetention("Своё число дней…")
	s.RetentionDaysEntry().SetText("abc")
	if s.RetentionError() == "" {
		t.Fatal("ошибка не показана")
	}
	if w := s.Content().MinSize().Width; w > phoneWidth {
		t.Fatalf("минимальная ширина экрана настроек %.0f > %d", w, phoneWidth)
	}
}

// Направление чтения: по умолчанию «Слева направо», выбор сохраняется и
// показывается после перезапуска.
func TestReaderDirectionCard(t *testing.T) {
	st := storage.NewMemSettings()
	s := newTestSettings(t, st)
	if got := s.ReaderDirectionLabel(); got != i18n.T("settings.reader.ltr") {
		t.Fatalf("по умолчанию %q", got)
	}
	s.SelectReaderDirection(app.ReaderDirectionRTL)
	if app.ReaderDirection(st) != app.ReaderDirectionRTL {
		t.Fatal("выбор не сохранён")
	}
	if got := newTestSettings(t, st).ReaderDirectionLabel(); got != i18n.T("settings.reader.rtl") {
		t.Fatalf("после перезапуска %q", got)
	}
}

// Двойной тап: по умолчанию 200%, выбор сохраняется и показывается после перезапуска.
func TestDoubleTapCard(t *testing.T) {
	st := storage.NewMemSettings()
	s := newTestSettings(t, st)
	if got := s.DoubleTapLabel(); got != "200%" {
		t.Fatalf("по умолчанию %q", got)
	}
	s.SelectDoubleTap(app.ReaderDoubleTapOff)
	if app.ReaderDoubleTap(st) != 0 {
		t.Fatal("«Выключен» не сохранён")
	}
	if got := newTestSettings(t, st).DoubleTapLabel(); got != i18n.T("settings.reader.double_tap_off") {
		t.Fatalf("после перезапуска %q", got)
	}
	s.SelectDoubleTap("300")
	if app.ReaderDoubleTap(st) != 3 {
		t.Fatal("300% не сохранено")
	}
}

// fakeCovers — кэш обложек: Size и Clear ждут разрешения из теста.
type fakeCovers struct {
	size    int64
	sizeGo  chan struct{}
	clearGo chan struct{}
	cleared bool
}

func (f *fakeCovers) Size() (int64, error) {
	<-f.sizeGo
	return f.size, nil
}

func (f *fakeCovers) Clear() error {
	<-f.clearGo
	f.size, f.cleared = 0, true
	return nil
}

// Кэш обложек: «…» во время подсчёта, затем объём; очистка без
// подтверждения с уведомлением, кнопка недоступна во время очистки.
func TestCoverCacheSetting(t *testing.T) {
	a := test.NewTempApp(t)
	svc := app.NewForTest(library.NewDirSource(t.TempDir(), nil), nil, storage.NewMemSettings())
	fc := &fakeCovers{size: 200 * 50 << 10, sizeGo: make(chan struct{}, 4), clearGo: make(chan struct{})}
	svc.Covers = fc
	var notes []string
	s := NewSettings(a, a.NewWindow("t"), svc, func(n string) { notes = append(notes, n) }, nil, nil, nil, nil, nil)
	q := make(chan func(), 16)
	s.SetDispatcher(func(f func()) { q <- f })
	run := func() {
		t.Helper()
		select {
		case f := <-q:
			f()
		case <-time.After(3 * time.Second):
			t.Fatal("нет результата фоновой операции")
		}
	}

	s.UpdateCoverCache()
	if got := s.CoverCacheText(); got != "Кэш обложек: …" {
		t.Fatalf("во время подсчёта %q", got)
	}
	fc.sizeGo <- struct{}{}
	run()
	if got := s.CoverCacheText(); got != "Кэш обложек: 9,8 МБ" {
		t.Fatalf("объём %q", got)
	}

	test.Tap(s.CoverClearButton())
	if !s.CoverClearButton().Disabled() {
		t.Fatal("во время очистки кнопка должна быть недоступна")
	}
	close(fc.clearGo)
	fc.sizeGo <- struct{}{}
	run() // очистка завершена
	if !fc.cleared || s.CoverClearButton().Disabled() || len(notes) != 1 || notes[0] != "Кэш обложек очищен" {
		t.Fatalf("очистка %v, кнопка недоступна %v, уведомления %q", fc.cleared, s.CoverClearButton().Disabled(), notes)
	}
	run() // подсчёт после очистки
	if got := s.CoverCacheText(); got != "Кэш обложек: 0 МБ" {
		t.Fatalf("после очистки %q", got)
	}
}

// Без каталога — «0 МБ», кнопка недоступна.
func TestCoverCacheWithoutCatalog(t *testing.T) {
	s := newTestSettings(t, storage.NewMemSettings())
	s.UpdateCoverCache()
	if got := s.CoverCacheText(); got != "Кэш обложек: 0 МБ" || !s.CoverClearButton().Disabled() {
		t.Fatalf("строка %q, кнопка недоступна %v", got, s.CoverClearButton().Disabled())
	}
}
