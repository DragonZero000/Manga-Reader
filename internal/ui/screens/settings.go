package screens

import (
	"errors"
	"log"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"mangareader/internal/app"
	"mangareader/internal/display"
	"mangareader/internal/i18n"
	"mangareader/internal/search"
)

// Settings — экран настроек: язык, папка библиотеки, поиск, браузер и
// сведения о версии.
type Settings struct {
	svc *app.Services
	// language — выбор языка интерфейса; languageCodes — код варианта
	// (i18n.Auto или код языка) по индексу в language.Options
	language      *widget.RadioGroup
	languageCodes []string
	// languageHint — «Язык изменится после перезапуска» на выбранном языке
	languageHint *widget.Label
	// searchMode — выбор режима поиска
	searchMode *widget.RadioGroup
	// tabSuggest — «Выбирать подсказку клавишей Tab»; OnTabSuggest вызывается
	// после смены и немедленно применяется на экране поиска
	tabSuggest   *widget.Check
	OnTabSuggest func(bool)
	// statsCheck — «Показывать раздел» статистики; onStatsToggle получает
	// новое состояние и сохраняет его
	statsCheck   *widget.Check
	onStatsToggle func(bool)
	// randomMode — выбор режима кнопки 🎲
	randomMode *widget.RadioGroup
	// grid — «Карточек в ряду» (телефон) или «Размер карточек» (ПК)
	grid *widget.RadioGroup
	// sortField, sortDir — стартовая сортировка вкладок; OnSortChanged
	// вызывается после её смены
	sortField     *widget.Select
	sortDir       *widget.RadioGroup
	sortFields    map[string]search.Field
	OnSortChanged func()
	// readerDir — направление чтения в читалке; doubleTap — масштаб двойного тапа
	readerDir *widget.RadioGroup
	doubleTap *widget.Select
	// doubleTapValues — подпись → значение настройки двойного тапа
	doubleTapValues map[string]string
	// max60 — флажок «Ограничить 60 Гц» (nil — раздела «Экран» нет)
	max60 *widget.Check
	// retention — срок хранения данных удалённых произведений; retentionDays —
	// поле своего числа дней, retentionErr — ошибка в нём
	retention     *widget.Select
	retentionDays *widget.Entry
	retentionErr  *widget.Label
	path          *widget.Label
	copyBtn       *widget.Button
	browser       *browserCard // nil — встроенного браузера нет
	// mobileBrowser — раздел «Браузер» на Android (nil — нет)
	mobileBrowser *widget.Card
	mobileAvail   *availabilityControls
	// browserAvail — блок «Обозначение наличия» на Windows
	browserAvail *availabilityControls
	// coverSize — «Кэш обложек: N МБ», coverClear — «Очистить»;
	// coverSeq отбрасывает устаревшие подсчёты, clearing — идёт очистка.
	coverSize  *widget.Label
	coverClear *widget.Button
	coverSeq   int
	clearing   bool
	notify     func(string)
	// do выполняет функцию в UI-потоке (fyne.Do); подменяется в тестах.
	do     func(func())
	scroll *container.Scroll
	// cards — разделы; последний — «О программе»
	cards   *fyne.Container
	content fyne.CanvasObject
}

// NewSettings создаёт экран; choose открывает выбор папки (Android, иначе nil),
// onSearchMode получает новый режим поиска, onRandomMode — новый режим
// кнопки 🎲, onGrid вызывается после смены плотности сетки, onStatsToggle
// получает новое состояние показа раздела «Статистика». win — окно для
// диалогов.
func NewSettings(a fyne.App, win fyne.Window, svc *app.Services, notify func(string), choose func(), onSearchMode, onRandomMode func(string), onGrid func(), onStatsToggle func(bool)) *Settings {
	s := &Settings{svc: svc, notify: notify, do: fyne.Do, onStatsToggle: onStatsToggle}
	s.path = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
	s.path.Wrapping = fyne.TextWrapBreak

	items := []fyne.CanvasObject{s.path}
	if svc.CanChooseFolder {
		change := widget.NewButtonWithIcon(i18n.T("settings.library.change"), theme.FolderOpenIcon(), choose)
		items = append(items, change, cardNote(i18n.T("settings.library.hint")))
	} else {
		s.copyBtn = widget.NewButton(i18n.T("settings.library.copy"), func() {
			a.Clipboard().SetContent(svc.Library.Root())
			notify(i18n.T("settings.library.copied"))
		})
		items = append(items, s.copyBtn)
	}
	if svc.LibraryErr != nil {
		errLabel := cardNote(i18n.T("settings.library.error", "Error", ErrorText(svc.LibraryErr)))
		errLabel.Importance = widget.DangerImportance
		items = append(items, errLabel)
	}
	items = append(items, s.newCoverCache()...)

	libraryCard := widget.NewCard(i18n.T("settings.library.title"), "", container.NewVBox(items...))
	aboutCard := widget.NewCard(i18n.T("settings.about.title"), "", widget.NewLabel("MangaReader "+svc.Version))
	cards := container.NewVBox(s.newLanguageCard(), libraryCard, s.newSearchCard(onSearchMode),
		s.newStatsCard(), s.newSortCard(), s.newRandomCard(onRandomMode), s.newGridCard(onGrid), s.newReaderCard(), s.newRetentionCard())
	if displaySupported {
		cards.Add(s.newDisplayCard())
	}
	if svc.Browser != nil {
		s.browser = newBrowserCard(svc, win, notify)
		s.browserAvail = s.browser.avail
		cards.Add(s.browser.card)
	}
	if svc.MobileBrowser {
		card, avail := newMobileBrowserCard(svc, win, notify)
		s.mobileBrowser, s.mobileAvail = card, avail
		cards.Add(s.mobileBrowser)
	}
	cards.Add(aboutCard)
	s.cards = cards
	s.scroll = container.NewVScroll(cards)
	s.content = s.scroll
	s.Update()
	return s
}

// AddCard добавляет раздел перед «О программе» (раздел «Разработка»
// dev-сборки).
func (s *Settings) AddCard(c fyne.CanvasObject) {
	objs := s.cards.Objects
	last := objs[len(objs)-1]
	s.cards.Objects = append(append(objs[:len(objs)-1:len(objs)-1], c), last)
	s.cards.Refresh()
}

// newCoverCache — строка «Кэш обложек: N МБ» с кнопкой «Очистить» и
// пояснение. Без кэша на диске — «0 МБ», кнопка недоступна.
func (s *Settings) newCoverCache() []fyne.CanvasObject {
	s.coverSize = widget.NewLabel("")
	s.coverSize.Wrapping = fyne.TextWrapWord
	s.coverClear = widget.NewButtonWithIcon(i18n.T("settings.covers.clear"), theme.DeleteIcon(), s.clearCovers)
	if s.svc.Covers == nil {
		s.coverSize.SetText(i18n.T("settings.covers.size", "Size", i18n.MB(0)))
		s.coverClear.Disable()
	} else {
		s.coverSize.SetText(i18n.T("settings.covers.size", "Size", "…"))
	}
	return []fyne.CanvasObject{container.NewBorder(nil, nil, nil, s.coverClear, s.coverSize),
		cardNote(i18n.T("settings.covers.hint"))}
}

// UpdateCoverCache пересчитывает объём кэша обложек вне UI-потока; пока
// идёт подсчёт — «…». Вызывать из UI-потока (открытие вкладки «Настройки»).
func (s *Settings) UpdateCoverCache() {
	covers := s.svc.Covers
	if covers == nil {
		return
	}
	s.coverSeq++
	seq := s.coverSeq
	s.coverSize.SetText(i18n.T("settings.covers.size", "Size", "…"))
	go func() {
		n, err := covers.Size()
		if err != nil {
			log.Printf("cover cache size: %v", err)
		}
		s.do(func() {
			if seq == s.coverSeq {
				s.coverSize.SetText(i18n.T("settings.covers.size", "Size", i18n.MB(n)))
			}
		})
	}()
}

// clearCovers удаляет файлы кэша обложек вне UI-потока, без подтверждения;
// миниатюры в памяти остаются, видимые карточки не меняются.
func (s *Settings) clearCovers() {
	covers := s.svc.Covers
	if covers == nil || s.clearing {
		return
	}
	s.clearing = true
	s.coverClear.Disable()
	go func() {
		err := covers.Clear()
		s.do(func() {
			s.clearing = false
			s.coverClear.Enable()
			if err != nil {
				log.Printf("cover cache: %v", err)
				s.notify(i18n.T("settings.covers.clear_failed", "Error", ErrorText(err)))
			} else {
				s.notify(i18n.T("settings.covers.cleared"))
			}
			s.UpdateCoverCache()
		})
	}()
}

// SetDispatcher задаёт функцию выполнения в UI-потоке (для тестов).
func (s *Settings) SetDispatcher(do func(func())) { s.do = do }

// CoverCacheText — строка кэша обложек; CoverClearButton — «Очистить» (для тестов).
func (s *Settings) CoverCacheText() string { return s.coverSize.Text }

func (s *Settings) CoverClearButton() *widget.Button { return s.coverClear }

// cardNote — пояснение раздела настроек с переносом по словам. Подзаголовок
// widget.Card не переносится: длинный растягивает весь экран настроек шире
// телефона.
func cardNote(text string) *widget.Label {
	l := widget.NewLabel(text)
	l.Wrapping = fyne.TextWrapWord
	return l
}

// newLanguageCard — раздел «Язык / Language»: «Системный» и языки из файлов
// переводов, каждый — на самом этом языке. Выбор применяется при следующем
// запуске; до перезапуска показывается подсказка на выбранном языке.
func (s *Settings) newLanguageCard() *widget.Card {
	st := s.svc.Settings
	labels := []string{i18n.T("settings.language.system")}
	s.languageCodes = []string{i18n.Auto}
	for _, l := range i18n.Available() {
		labels = append(labels, l.Name)
		s.languageCodes = append(s.languageCodes, l.Code)
	}
	started := app.UILanguage(st)
	s.languageHint = cardNote("")
	s.languageHint.Hide()
	s.language = widget.NewRadioGroup(labels, nil)
	s.language.Required = true
	s.language.SetSelected(labels[s.languageIndex(started)])
	s.language.OnChanged = func(v string) {
		code := i18n.Auto
		for i, l := range labels {
			if l == v {
				code = s.languageCodes[i]
			}
		}
		app.SetUILanguage(st, code)
		if code == started {
			s.languageHint.Hide()
			return
		}
		lang := i18n.Resolve(code, i18n.SystemLocale())
		s.languageHint.SetText(i18n.TIn(lang, "settings.language.restart"))
		s.languageHint.Show()
	}
	return widget.NewCard(i18n.T("settings.language.title"), "", container.NewVBox(s.language, s.languageHint))
}

// languageIndex — вариант выбора для кода языка (неизвестный — «Системный»).
func (s *Settings) languageIndex(code string) int {
	for i, c := range s.languageCodes {
		if c == code {
			return i
		}
	}
	return 0
}

// Ключи перевода подписей режимов поиска.
var searchModeKeys = map[string]string{
	app.SearchModeDynamic: "settings.search.dynamic",
	app.SearchModeSubmit:  "settings.search.submit",
}

// newSearchCard — раздел «Поиск»: режим запуска запроса.
func (s *Settings) newSearchCard(onMode func(string)) *widget.Card {
	dynamic, submit := i18n.T(searchModeKeys[app.SearchModeDynamic]), i18n.T(searchModeKeys[app.SearchModeSubmit])
	s.searchMode = widget.NewRadioGroup([]string{dynamic, submit}, nil)
	s.searchMode.Required = true
	s.searchMode.SetSelected(i18n.T(searchModeKeys[app.SearchMode(s.svc.Settings)]))
	s.searchMode.OnChanged = func(v string) {
		mode := app.SearchModeDynamic
		if v == submit {
			mode = app.SearchModeSubmit
		}
		s.svc.Settings.SetString(app.KeySearchMode, mode)
		if onMode != nil {
			onMode(mode)
		}
	}
	s.tabSuggest = widget.NewCheck(i18n.T("settings.search.tab_suggest"), func(on bool) {
		app.SetSearchTabSuggest(s.svc.Settings, on)
		if s.OnTabSuggest != nil {
			s.OnTabSuggest(on)
		}
	})
	s.tabSuggest.SetChecked(app.SearchTabSuggest(s.svc.Settings))
	return widget.NewCard(i18n.T("settings.search.title"), "",
		container.NewVBox(s.searchMode, s.tabSuggest,
			cardNote(i18n.T("settings.search.hint")),
			cardNote(i18n.T("settings.search.tab_hint"))))
}

// TabSuggestCheck — флажок «Выбирать подсказку клавишей Tab» (для тестов).
func (s *Settings) TabSuggestCheck() *widget.Check { return s.tabSuggest }

// newStatsCard — раздел «Статистика»: показывать ли раздел.
func (s *Settings) newStatsCard() *widget.Card {
	s.statsCheck = widget.NewCheck(i18n.T("settings.stats.show"), nil)
	s.statsCheck.SetChecked(app.StatsEnabled(s.svc.Settings))
	s.statsCheck.OnChanged = func(on bool) {
		if s.onStatsToggle != nil {
			s.onStatsToggle(on)
		}
	}
	return widget.NewCard(i18n.T("settings.stats.title"), "", container.NewVBox(s.statsCheck))
}

// StatsCheck — флажок «Показывать раздел» статистики (для тестов).
func (s *Settings) StatsCheck() *widget.Check { return s.statsCheck }

// newSortCard — раздел «Сортировка по умолчанию»: поле и направление, общие
// для Библиотеки и Поиска.
func (s *Settings) newSortCard() *widget.Card {
	cur := app.StartSort(s.svc.Settings)
	labels := make([]string, len(app.SortFields))
	s.sortFields = map[string]search.Field{}
	for i, f := range app.SortFields {
		labels[i] = i18n.T(sortFieldKeys[f])
		s.sortFields[labels[i]] = f
	}
	asc, desc := i18n.T("settings.sort.asc"), i18n.T("settings.sort.desc")
	s.sortField = widget.NewSelect(labels, nil)
	s.sortField.SetSelected(i18n.T(sortFieldKeys[cur.Field]))
	s.sortDir = widget.NewRadioGroup([]string{asc, desc}, nil)
	s.sortDir.Required = true
	if cur.Desc {
		s.sortDir.SetSelected(desc)
	} else {
		s.sortDir.SetSelected(asc)
	}
	save := func() {
		f, ok := s.sortFields[s.sortField.Selected]
		if !ok {
			return
		}
		app.SetStartSort(s.svc.Settings, search.Sort{Field: f, Desc: s.sortDir.Selected == desc})
		if s.OnSortChanged != nil {
			s.OnSortChanged()
		}
	}
	s.sortField.OnChanged = func(string) { save() }
	s.sortDir.OnChanged = func(string) { save() }
	return widget.NewCard(i18n.T("settings.sort.title"), "", container.NewVBox(
		widget.NewLabel(i18n.T("settings.sort.field")), s.sortField, s.sortDir,
		cardNote(i18n.T("settings.sort.hint"))))
}

// SelectSortField выбирает поле стартовой сортировки так, как пользователь
// (для тестов).
func (s *Settings) SelectSortField(f search.Field) {
	s.sortField.SetSelected(i18n.T(sortFieldKeys[f]))
}

// SelectSortDesc выбирает направление стартовой сортировки так, как
// пользователь (для тестов).
func (s *Settings) SelectSortDesc(desc bool) {
	if desc {
		s.sortDir.SetSelected(i18n.T("settings.sort.desc"))
	} else {
		s.sortDir.SetSelected(i18n.T("settings.sort.asc"))
	}
}

// Ключи перевода подписей направления чтения.
var readerDirKeys = map[string]string{
	app.ReaderDirectionLTR: "settings.reader.ltr",
	app.ReaderDirectionRTL: "settings.reader.rtl",
}

// newReaderCard — раздел «Читалка»: направление чтения и двойной тап.
// Применяется при следующем открытии читалки.
func (s *Settings) newReaderCard() *widget.Card {
	ltr, rtl := i18n.T(readerDirKeys[app.ReaderDirectionLTR]), i18n.T(readerDirKeys[app.ReaderDirectionRTL])
	s.readerDir = widget.NewRadioGroup([]string{ltr, rtl}, nil)
	s.readerDir.Required = true
	s.readerDir.SetSelected(i18n.T(readerDirKeys[app.ReaderDirection(s.svc.Settings)]))
	s.readerDir.OnChanged = func(v string) {
		dir := app.ReaderDirectionLTR
		if v == rtl {
			dir = app.ReaderDirectionRTL
		}
		app.SetReaderDirection(s.svc.Settings, dir)
	}
	// двойной тап — выпадающий список: на телефоне пять вариантов в ряд не помещаются
	labels := make([]string, len(app.ReaderDoubleTapOptions))
	s.doubleTapValues = map[string]string{}
	for i, v := range app.ReaderDoubleTapOptions {
		labels[i] = doubleTapLabel(v)
		s.doubleTapValues[labels[i]] = v
	}
	s.doubleTap = widget.NewSelect(labels, nil)
	s.doubleTap.SetSelected(doubleTapLabel(app.ReaderDoubleTapValue(s.svc.Settings)))
	s.doubleTap.OnChanged = func(label string) {
		if v, ok := s.doubleTapValues[label]; ok {
			app.SetReaderDoubleTap(s.svc.Settings, v)
		}
	}
	return widget.NewCard(i18n.T("settings.reader.title"), "", container.NewVBox(
		widget.NewLabel(i18n.T("settings.reader.direction")), s.readerDir,
		cardNote(i18n.T("settings.reader.hint")),
		widget.NewLabel(i18n.T("settings.reader.double_tap")), s.doubleTap,
		cardNote(i18n.T("settings.reader.double_tap_hint"))))
}

// doubleTapLabel — подпись значения настройки двойного тапа.
func doubleTapLabel(v string) string {
	if v == app.ReaderDoubleTapOff {
		return i18n.T("settings.reader.double_tap_off")
	}
	return v + "%"
}

// SelectDoubleTap выбирает значение двойного тапа так, как пользователь (для тестов).
func (s *Settings) SelectDoubleTap(v string) { s.doubleTap.SetSelected(doubleTapLabel(v)) }

// DoubleTapLabel — подпись выбранного значения двойного тапа (для тестов).
func (s *Settings) DoubleTapLabel() string { return s.doubleTap.Selected }

// SelectReaderDirection выбирает направление чтения так, как пользователь (для тестов).
func (s *Settings) SelectReaderDirection(dir string) {
	s.readerDir.SetSelected(i18n.T(readerDirKeys[dir]))
}

// ReaderDirectionLabel — подпись выбранного направления чтения (для тестов).
func (s *Settings) ReaderDirectionLabel() string { return s.readerDir.Selected }

// Ключи перевода подписей режимов кнопки 🎲.
var randomModeKeys = map[string]string{
	app.RandomModeRepeat:   "settings.random.repeat",
	app.RandomModeNoRepeat: "settings.random.norepeat",
}

// newRandomCard — раздел «Случайный выбор»: режим кнопки 🎲.
func (s *Settings) newRandomCard(onMode func(string)) *widget.Card {
	repeat, noRepeat := i18n.T(randomModeKeys[app.RandomModeRepeat]), i18n.T(randomModeKeys[app.RandomModeNoRepeat])
	s.randomMode = widget.NewRadioGroup([]string{repeat, noRepeat}, nil)
	s.randomMode.Required = true
	s.randomMode.SetSelected(i18n.T(randomModeKeys[app.RandomMode(s.svc.Settings)]))
	s.randomMode.OnChanged = func(v string) {
		mode := app.RandomModeRepeat
		if v == noRepeat {
			mode = app.RandomModeNoRepeat
		}
		app.SetRandomMode(s.svc.Settings, mode)
		if onMode != nil {
			onMode(mode)
		}
	}
	return widget.NewCard(i18n.T("settings.random.title"), "",
		container.NewVBox(s.randomMode, cardNote(i18n.T("settings.random.hint"))))
}

// Ключи перевода подписей настройки «Размер карточек» (ПК).
var gridSizeKeys = map[string]string{
	app.GridSizeSmall:  "settings.grid.small",
	app.GridSizeMedium: "settings.grid.medium",
	app.GridSizeLarge:  "settings.grid.large",
}

// newGridCard — раздел «Сетка»: «Карточек в ряду» на телефоне, «Размер
// карточек» на ПК. Настройка общая для библиотеки и поиска.
func (s *Settings) newGridCard(onChange func()) *widget.Card {
	st := s.svc.Settings
	var title, hint string
	if isMobile() {
		title, hint = i18n.T("settings.grid.columns"), i18n.T("settings.grid.columns_hint")
		s.grid = widget.NewRadioGroup([]string{"2", "3", "4"}, nil)
		s.grid.SetSelected(strconv.Itoa(app.GridColumns(st)))
		s.grid.OnChanged = func(v string) {
			if n, err := strconv.Atoi(v); err == nil {
				app.SetGridColumns(st, n)
			}
			if onChange != nil {
				onChange()
			}
		}
	} else {
		title, hint = i18n.T("settings.grid.size"), i18n.T("settings.grid.size_hint")
		sizes := []string{app.GridSizeSmall, app.GridSizeMedium, app.GridSizeLarge}
		labels := make([]string, len(sizes))
		for i, v := range sizes {
			labels[i] = i18n.T(gridSizeKeys[v])
		}
		s.grid = widget.NewRadioGroup(labels, nil)
		s.grid.SetSelected(i18n.T(gridSizeKeys[app.GridSize(st)]))
		s.grid.OnChanged = func(label string) {
			for i, v := range sizes {
				if labels[i] == label {
					app.SetGridSize(st, v)
				}
			}
			if onChange != nil {
				onChange()
			}
		}
	}
	s.grid.Horizontal = true
	s.grid.Required = true
	return widget.NewCard(i18n.T("settings.grid.title"), "",
		container.NewVBox(widget.NewLabel(title), s.grid, cardNote(hint)))
}

// SelectGrid выбирает плотность сетки так, как пользователь: подпись
// варианта («3» или «Крупные»); для тестов.
func (s *Settings) SelectGrid(label string) { s.grid.SetSelected(label) }

// GridLabel — выбранная плотность сетки (подпись); для тестов.
func (s *Settings) GridLabel() string { return s.grid.Selected }

// retentionPresets — готовые варианты срока хранения: дни и ключ подписи.
var retentionPresets = []struct {
	days int
	key  string
}{
	{1, "settings.userdata.day"},
	{7, "settings.userdata.week"},
	{30, "settings.userdata.month"},
	{90, "settings.userdata.months3"},
	{365, "settings.userdata.year"},
	{0, "settings.userdata.forever"},
}

// errRetentionDays — недопустимое своё число дней.
var errRetentionDays = errors.New("invalid number of days")

// parseRetentionDays — своё число дней: целое от 1 до app.MaxRetentionDays.
func parseRetentionDays(text string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || n < 1 || n > app.MaxRetentionDays {
		return 0, errRetentionDays
	}
	return n, nil
}

// newRetentionCard — раздел «Данные удалённых произведений»: сколько хранить
// данные произведения, файл которого не найден. Готовые варианты и «Своё
// число дней…» с полем ввода; сохраняется только допустимое число.
func (s *Settings) newRetentionCard() *widget.Card {
	st := s.svc.Settings
	custom := i18n.T("settings.userdata.custom")
	labels := make([]string, 0, len(retentionPresets)+1)
	for _, p := range retentionPresets {
		labels = append(labels, i18n.T(p.key))
	}
	labels = append(labels, custom)

	s.retentionErr = cardNote(i18n.T("settings.userdata.days_invalid", "Max", app.MaxRetentionDays))
	s.retentionErr.Importance = widget.DangerImportance
	s.retentionErr.Hide()
	s.retentionDays = widget.NewEntry()
	s.retentionDays.SetPlaceHolder(i18n.T("settings.userdata.days_placeholder"))
	s.retentionDays.Validator = func(text string) error {
		_, err := parseRetentionDays(text)
		return err
	}
	s.retentionDays.OnChanged = func(text string) {
		n, err := parseRetentionDays(text)
		if err != nil {
			s.retentionErr.Show()
			return
		}
		s.retentionErr.Hide()
		app.SetRetentionDays(st, n)
	}

	s.retention = widget.NewSelect(labels, nil)
	days := app.RetentionDays(st)
	selected := custom
	for i, p := range retentionPresets {
		if p.days == days {
			selected = labels[i]
		}
	}
	s.retention.SetSelected(selected)
	if selected == custom {
		s.retentionDays.SetText(strconv.Itoa(days))
	} else {
		s.retentionDays.Hide()
	}
	s.retention.OnChanged = func(v string) {
		if v == custom {
			if d := app.RetentionDays(st); d > 0 {
				s.retentionDays.SetText(strconv.Itoa(d))
			}
			s.retentionDays.Show()
			return
		}
		s.retentionDays.Hide()
		s.retentionErr.Hide()
		for i, p := range retentionPresets {
			if labels[i] == v {
				app.SetRetentionDays(st, p.days)
			}
		}
	}
	return widget.NewCard(i18n.T("settings.userdata.title"), "", container.NewVBox(
		cardNote(i18n.T("settings.userdata.keep")), s.retention, s.retentionDays, s.retentionErr,
		cardNote(i18n.T("settings.userdata.hint"))))
}

// SelectRetention выбирает срок хранения так, как пользователь: подпись
// варианта (для тестов).
func (s *Settings) SelectRetention(label string) { s.retention.SetSelected(label) }

// RetentionLabel — выбранный вариант срока хранения (подпись); для тестов.
func (s *Settings) RetentionLabel() string { return s.retention.Selected }

// RetentionDaysEntry — поле своего числа дней; для тестов.
func (s *Settings) RetentionDaysEntry() *widget.Entry { return s.retentionDays }

// RetentionError — ошибка своего числа дней («» — нет); для тестов.
func (s *Settings) RetentionError() string {
	if !s.retentionErr.Visible() {
		return ""
	}
	return s.retentionErr.Text
}

// Частота экрана; подменяются в тестах.
var (
	displaySupported = display.Supported
	setMax60         = display.SetMax60
)

// newDisplayCard — раздел «Экран» (Android): ограничение частоты 60 Гц.
func (s *Settings) newDisplayCard() *widget.Card {
	s.max60 = widget.NewCheck(i18n.T("settings.display.max60"), nil)
	s.max60.SetChecked(app.DisplayMax60(s.svc.Settings))
	s.max60.OnChanged = func(on bool) {
		app.SetDisplayMax60(s.svc.Settings, on)
		if err := setMax60(on); err != nil {
			log.Printf("display refresh rate: %v", err)
		}
	}
	return widget.NewCard(i18n.T("settings.display.title"), "",
		container.NewVBox(s.max60, cardNote(i18n.T("settings.display.hint"))))
}

// DisplayCheck — флажок «Ограничить 60 Гц» (nil — раздела нет); для тестов.
func (s *Settings) DisplayCheck() *widget.Check { return s.max60 }

// SelectSearchMode выбирает режим поиска так, как пользователь (для тестов).
func (s *Settings) SelectSearchMode(mode string) {
	s.searchMode.SetSelected(i18n.T(searchModeKeys[mode]))
}

// SelectRandomMode выбирает режим кнопки 🎲 так, как пользователь (для тестов).
func (s *Settings) SelectRandomMode(mode string) {
	s.randomMode.SetSelected(i18n.T(randomModeKeys[mode]))
}

// RandomModeLabel — выбранный режим кнопки 🎲 (подпись); для тестов.
func (s *Settings) RandomModeLabel() string { return s.randomMode.Selected }

// SearchModeLabel — выбранный режим поиска (подпись); для тестов.
func (s *Settings) SearchModeLabel() string { return s.searchMode.Selected }

// SelectLanguage выбирает язык так, как пользователь: код языка или
// i18n.Auto (для тестов).
func (s *Settings) SelectLanguage(code string) {
	s.language.SetSelected(s.language.Options[s.languageIndex(code)])
}

// LanguageHint — подсказка о перезапуске («» — скрыта); для тестов.
func (s *Settings) LanguageHint() string {
	if !s.languageHint.Visible() {
		return ""
	}
	return s.languageHint.Text
}

func (s *Settings) Content() fyne.CanvasObject { return s.content }

// Scroller — прокрутка экрана настроек (для замера).
func (s *Settings) Scroller() ScrollTarget { return ScrollOf(s.scroll) }

// SetBrowserRunning отражает, открыт ли встроенный браузер. Вызывать из UI-потока.
func (s *Settings) SetBrowserRunning(running bool) {
	if s.browser != nil {
		s.browser.SetRunning(running)
	}
}

// availability возвращает блок «Обозначение наличия» текущей платформы.
func (s *Settings) availability() *availabilityControls {
	if s.browserAvail != nil {
		return s.browserAvail
	}
	return s.mobileAvail
}

// AvailabilityShowCheck — флажок «Показывать обозначение наличия» (для тестов).
func (s *Settings) AvailabilityShowCheck() *widget.Check { return s.availability().show }

// AvailabilityStyleSelect — выбор «Вид обозначения» (для тестов).
func (s *Settings) AvailabilityStyleSelect() *widget.Select { return s.availability().style }

// AvailabilityCurrentPageCheck — флажок «Плашка и бейдж текущей страницы» (для тестов).
func (s *Settings) AvailabilityCurrentPageCheck() *widget.Check {
	return s.availability().currentPage
}

// AvailabilityTitleMatchCheck — флажок «Сопоставлять по названию…» (для тестов).
func (s *Settings) AvailabilityTitleMatchCheck() *widget.Check {
	return s.availability().titleMatch
}

// AvailabilityClickSelect — выбор «Клик по обозначению» (для тестов).
func (s *Settings) AvailabilityClickSelect() *widget.Select { return s.availability().click }

// AvailabilityBlacklistEntry — поле «Сайты без обозначения» (для тестов).
func (s *Settings) AvailabilityBlacklistEntry() *widget.Entry {
	return s.availability().blacklist
}

// BrowserCard — раздел «Браузер» (nil — нет); для тестов.
func (s *Settings) BrowserCard() fyne.CanvasObject {
	switch {
	case s.browser != nil:
		return s.browser.card
	case s.mobileBrowser != nil:
		return s.mobileBrowser
	}
	return nil
}

// Update показывает текущую папку (после её смены).
func (s *Settings) Update() {
	root := s.svc.Library.Root()
	if root == "" {
		root = i18n.T("settings.library.not_selected")
	}
	s.path.SetText(root)
	if s.copyBtn != nil && s.svc.Library.Root() == "" {
		s.copyBtn.Disable()
	}
}
