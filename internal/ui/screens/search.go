package screens

import (
	"context"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"mangareader/internal/app"
	"mangareader/internal/i18n"
	"mangareader/internal/library"
	"mangareader/internal/model"
	"mangareader/internal/search"
)

// searchDelay — задержка поиска в режиме «При вводе» после последнего
// изменения текста.
const searchDelay = 500 * time.Millisecond

// suggestDelay — короткая задержка запроса подсказок тегов; не зависит от
// режима выполнения поиска.
const suggestDelay = 150 * time.Millisecond

// maxSuggestions — подсказок на экране.
const maxSuggestions = 3

// minSuggestPrefix — минимальная длина нормализованного префикса подсказки.
const minSuggestPrefix = 2

// helpExamples — справка по синтаксису при пустом запросе: запрос (синтаксис
// от языка не зависит) и ключ перевода пояснения.
var helpExamples = [][2]string{
	{"school", "search.help.word"},
	{`"english name"`, "search.help.phrase"},
	{`tag:"tag 1"`, "search.help.tag"},
	{`artist:"artist 1"`, "search.help.typed_tag"},
	{`-tag:yuri`, "search.help.exclude"},
	{`-school`, "search.help.exclude_word"},
	{`-"english name"`, "search.help.exclude_phrase"},
	{`custom-tag:"my fav"`, "search.help.custom_tag"},
	{`hidden-tag:yuri`, "search.help.hidden_tag"},
	{"missing:artist", "search.help.missing"},
	{"pages:>20", "search.help.pages"},
	{"uploaded:2024", "search.help.uploaded"},
	{"size:>10mb", "search.help.size"},
	{"favorites:>100  id:535147", "search.help.favorites"},
	{"school pages:>20 -tag:yuri", "search.help.combined"},
}

// Search — экран поиска: поле запроса, статус, результаты сеткой или справка.
// Запрос выполняется по паузе в вводе (app.SearchModeDynamic) или по кнопке
// (app.SearchModeSubmit). Состояние меняется только в UI-потоке.
type Search struct {
	index search.Index
	src   *library.Source
	// do выполняет функцию в UI-потоке (fyne.Do); подменяется в тестах.
	do func(func())

	entry      *searchEntry
	clearBtn   *widget.Button
	runBtn     *widget.Button
	random     *randomButton
	status     *widget.Label
	sort       *sortControl
	grid       *galleryGrid
	help       fyne.CanvasObject
	helpKeys   *widget.Label
	content    fyne.CanvasObject
	suggBox    *fyne.Container
	chips      *fyne.Container
	emptyClear *widget.Button

	// Подсказки тегов: независимые от поиска поколение, таймер и context.
	suggItems  []search.TagCount
	suggRows   []*suggestionRow
	suggCtx    search.SuggestContext
	suggActive int // -1 — активного варианта нет
	suggGen    int
	suggTimer  *time.Timer
	suggCancel context.CancelFunc
	suggDelay  time.Duration
	// tabSuggest — Tab выбирает подсказку (настройка); Enter не зависит от неё.
	tabSuggest bool
	// chipTokens — исходные токены свободных исключений, показанных чипами.
	chipTokens []search.Token

	mode  string
	delay time.Duration
	// last — текст последнего выполненного запроса («» — запросов не было);
	// его повторяет Rerun.
	last string
	// rev — номер изменения библиотеки (nil — Rerun выполняет всегда);
	// lastRev — номер при выполнении last.
	rev     func() int
	lastRev int
	// helpDone — запрос уже выполнялся, справка больше не показывается.
	helpDone bool
	// filling — поле меняется программно: OnChanged не запускает подсказки и
	// таймер.
	filling bool
	// total — число найденных последним запросом (строка статуса).
	total int

	seq      int         // номер последнего запуска; старые результаты отбрасываются
	timer    *time.Timer // задержка поиска при вводе
	timerGen int         // номер ожидания; устаревшие срабатывания таймера отбрасываются
}

// NewSearch создаёт экран; metrics — размер карточек, общий с библиотекой;
// actions — действия карточки результата (нажатие — actions.Open).
func NewSearch(svc *app.Services, metrics *GridMetrics, actions *GalleryActions) *Search {
	s := &Search{index: svc.Index, src: svc.Library, do: fyne.Do, delay: searchDelay,
		suggDelay: suggestDelay, suggActive: -1, tabSuggest: app.SearchTabSuggest(svc.Settings)}

	s.entry = newSearchEntry()
	s.entry.SetPlaceHolder(i18n.T("search.placeholder"))
	s.entry.onKey = s.suggestionKey
	s.entry.acceptsTab = func() bool { return s.tabSuggest && s.suggestionsVisible() }
	s.entry.OnChanged = func(string) { s.textChanged() }
	s.entry.OnSubmitted = func(string) { s.submitted() }

	s.status = widget.NewLabel("")
	s.status.Wrapping = fyne.TextWrapWord
	s.grid = newGalleryGrid(svc.Thumbs, metrics, actions)
	s.help, s.helpKeys = newSearchHelp(s.tabSuggest)

	s.clearBtn = widget.NewButtonWithIcon("", theme.ContentClearIcon(), s.Clear)
	s.runBtn = widget.NewButtonWithIcon("", theme.SearchIcon(), func() { s.execute(s.entry.Text) })
	s.emptyClear = widget.NewButtonWithIcon(i18n.T("search.clear"), theme.ContentClearIcon(), s.Clear)
	s.emptyClear.Hide()
	// 🎲 — из результата в сетке; ошибка разбора сетку не меняет
	s.random = newRandomButton(app.RandomMode(svc.Settings), s.grid.Items, func(g model.Gallery) { actions.Open(g) })
	buttons := container.NewHBox(s.clearBtn, s.runBtn, s.random.btn)
	s.sort = newSortControl(func() search.Sort { return app.StartSort(svc.Settings) }, s.resort)
	s.suggBox = container.NewVBox()
	s.suggBox.Hide()
	s.chips = container.New(layout.NewRowWrapLayoutWithCustomPadding(0, theme.Padding()/2))
	s.chips.Hide()
	top := container.NewVBox(
		container.NewBorder(nil, nil, nil, buttons, s.entry),
		s.chips,
		s.suggBox,
		container.NewBorder(nil, nil, s.emptyClear, s.sort.btn, s.status))
	s.content = container.NewBorder(top, nil, nil, nil, container.NewStack(s.help, s.grid.Widget()))
	s.setStatus("", false)
	s.grid.Widget().Hide()
	s.SetMode(app.SearchMode(svc.Settings))
	return s
}

// SetDispatcher задаёт функцию выполнения в UI-потоке (для тестов).
func (s *Search) SetDispatcher(do func(func())) {
	s.do = do
	s.grid.do = do
}

// SetDelay задаёт задержку режима «При вводе» (для тестов).
func (s *Search) SetDelay(d time.Duration) { s.delay = d }

func (s *Search) Content() fyne.CanvasObject { return s.content }

// SetMode переключает режим поиска: отменяет ожидающий запрос, показывает
// кнопку поиска только в режиме «По кнопке».
func (s *Search) SetMode(mode string) {
	s.cancelTimer()
	s.mode = mode
	if mode == app.SearchModeSubmit {
		s.runBtn.Show()
	} else {
		s.runBtn.Hide()
	}
}

// resort упорядочивает последнюю выдачу новой сортировкой и показывает её
// с начала; запрос к индексу не выполняется.
func (s *Search) resort(v search.Sort) {
	s.grid.SetItems(sortedCopy(s.grid.Items(), v))
	s.grid.ScrollToTop()
}

// StartSortChanged применяет новую стартовую сортировку, если на вкладке
// сортировку вручную не меняли.
func (s *Search) StartSortChanged() {
	if s.sort.StartChanged() {
		s.resort(s.sort.Sort())
	}
}

// Sort — контрол сортировки (для тестов).
func (s *Search) Sort() *sortControl { return s.sort }

// SetRandomMode задаёт режим кнопки 🎲 и начинает круг заново.
func (s *Search) SetRandomMode(mode string) { s.random.picker.SetMode(mode) }

// SetQuery заполняет поле и сразу выполняет поиск в любом режиме.
func (s *Search) SetQuery(text string) {
	s.setText(text)
	s.execute(text)
}

// Clear очищает поле и отменяет ожидающий запрос; результаты остаются.
func (s *Search) Clear() {
	s.setText("")
}

// SetRevision задаёт номер изменения библиотеки: Rerun выполняет запрос,
// только если номер изменился с прошлого выполнения.
func (s *Search) SetRevision(rev func() int) { s.rev = rev }

// Rerun повторяет последний выполненный запрос (после сканирования, при
// открытии вкладки), если библиотека изменилась с его выполнения: иначе
// результаты прежние и сетка не перерисовывается. До первого запроса
// остаётся справка.
func (s *Search) Rerun() {
	if s.rev != nil && s.last != "" && s.rev() == s.lastRev {
		return
	}
	s.execute(s.last)
}

// setText меняет поле без запуска таймера: отменяет ожидание и подсказки.
func (s *Search) setText(text string) {
	s.cancelTimer()
	s.clearSuggestions()
	s.filling = true
	s.entry.SetText(text)
	s.filling = false
	s.updateChips()
}

// textChanged — текст поля изменился при вводе: чипы, подсказки и поиск.
func (s *Search) textChanged() {
	if s.filling {
		return
	}
	s.updateChips()
	s.scheduleSuggest()
	s.changed()
}

// changed — текст поля изменился при вводе.
func (s *Search) changed() {
	if s.filling || s.mode != app.SearchModeDynamic {
		return
	}
	s.schedule()
}

// submitted — Enter в поле: в режиме «При вводе» только снимает фокус
// (закрывает клавиатуру), таймер продолжает идти.
func (s *Search) submitted() {
	if s.mode == app.SearchModeSubmit {
		s.execute(s.entry.Text)
		return
	}
	if c := fyne.CurrentApp().Driver().CanvasForObject(s.entry); c != nil {
		c.Unfocus()
	}
}

// schedule (пере)запускает ожидание паузы в вводе.
func (s *Search) schedule() {
	s.cancelTimer()
	gen := s.timerGen
	s.timer = time.AfterFunc(s.delay, func() {
		s.do(func() {
			// Stop не отменяет срабатывание, уже поставленное в очередь
			if gen == s.timerGen {
				s.execute(s.entry.Text)
			}
		})
	})
}

func (s *Search) cancelTimer() {
	s.timerGen++
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}

// execute выполняет запрос: разбор — сразу, поиск — в фоне. Пустой текст
// не выполняется — на экране остаётся прежнее состояние.
func (s *Search) execute(text string) {
	s.cancelTimer()
	// основной запрос отменяет ожидающий запрос подсказок: он относится к
	// прежнему состоянию поля и не должен появляться после выдачи
	s.cancelSuggest()
	if strings.TrimSpace(text) == "" {
		return
	}
	s.last = text
	if s.rev != nil {
		s.lastRev = s.rev()
	}
	s.seq++
	seq := s.seq
	if !s.helpDone {
		s.helpDone = true
		s.help.Hide()
		s.grid.Widget().Show()
	}
	q, err := search.Parse(text)
	if err != nil {
		// прежние результаты остаются до исправления запроса
		s.setStatus(i18n.T("search.query_error", "Error", ErrorText(err)), true)
		return
	}
	terms := highlightTerms(q)
	go func() {
		keys, total, err := s.index.Search(context.Background(), q)
		items := make([]model.Gallery, 0, len(keys))
		for _, k := range keys {
			if g, ok := s.src.Get(k); ok {
				items = append(items, g)
			}
		}
		s.do(func() {
			if seq != s.seq {
				return // выполнен более новый запрос
			}
			s.apply(items, total, err, terms)
		})
	}()
}

func (s *Search) apply(items []model.Gallery, total int, err error, terms []string) {
	if err != nil {
		s.setStatus(i18n.T("search.failed", "Error", ErrorText(err)), true)
		return
	}
	s.grid.SetHighlights(terms)
	s.grid.SetItems(sortedCopy(items, s.sort.Sort()))
	s.total = total
	s.updateFound()
}

// updateFound показывает число найденных и включает 🎲, если есть результаты.
func (s *Search) updateFound() {
	s.random.update(len(s.grid.Items()))
	if s.total == 0 {
		s.setStatus(i18n.T("search.nothing"), false)
		s.emptyClear.Show()
	} else {
		s.setStatus(i18n.T("search.found", "Count", s.total), false)
		s.emptyClear.Hide()
	}
}

// Remove убирает галерею k из результатов сразу после удаления файла.
// Вызывать из UI-потока.
func (s *Search) Remove(k model.Key) {
	if !s.grid.Remove(k) {
		return
	}
	s.total = max(0, s.total-1)
	s.updateFound()
}

func (s *Search) setStatus(text string, isErr bool) {
	s.status.Importance = widget.MediumImportance
	if isErr {
		s.status.Importance = widget.DangerImportance
	}
	s.status.SetText(text)
	if text == "" {
		s.status.Hide()
	} else {
		s.status.Show()
	}
}

// newSearchHelp — справка: пример запроса и что он ищет, плюс клавиши
// подсказок по текущей настройке Tab.
func newSearchHelp(tabSuggest bool) (fyne.CanvasObject, *widget.Label) {
	form := container.New(layout.NewFormLayout())
	for _, ex := range helpExamples {
		q := widget.NewLabelWithStyle(ex[0], fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
		d := widget.NewLabel(i18n.T(ex[1]))
		d.Wrapping = fyne.TextWrapWord
		form.Add(q)
		form.Add(d)
	}
	keys := widget.NewLabel(helpKeysText(tabSuggest))
	keys.Wrapping = fyne.TextWrapWord
	title := widget.NewLabelWithStyle(i18n.T("search.help.title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	return container.NewVScroll(container.NewVBox(title, form, keys)), keys
}

// helpKeysText — описание выбора подсказок: Tab упоминается только при
// включённой настройке.
func helpKeysText(tabSuggest bool) string {
	if tabSuggest {
		return i18n.T("search.help.keys_tab")
	}
	return i18n.T("search.help.keys_enter")
}

// --- для тестов ---

// StatusText — текст строки статуса.
func (s *Search) StatusText() string { return s.status.Text }

// HelpVisible сообщает, показана ли справка.
func (s *Search) HelpVisible() bool { return s.help.Visible() }

// Scroller — прокрутка сетки результатов (для замера).
func (s *Search) Scroller() ScrollTarget { return s.grid }

// Results — галереи в сетке результатов.
func (s *Search) Results() []model.Gallery { return s.grid.Items() }

// GridColumns — число колонок сетки результатов (для тестов).
func (s *Search) GridColumns() int { return s.grid.grid.ColumnCount() }

// Query — текст поля запроса.
func (s *Search) Query() string { return s.entry.Text }

// TypeText заменяет текст поля так, как при вводе.
func (s *Search) TypeText(text string) { s.entry.SetText(text) }

// Submit — нажатие Enter в поле.
func (s *Search) Submit() { s.entry.OnSubmitted(s.entry.Text) }

// PressSearch — нажатие кнопки поиска.
func (s *Search) PressSearch() { s.runBtn.OnTapped() }

// Seq — число выполненных запросов.
func (s *Search) Seq() int { return s.seq }

// SearchButtonVisible сообщает, показана ли кнопка поиска.
func (s *Search) SearchButtonVisible() bool { return s.runBtn.Visible() }

// RandomButton — кнопка 🎲.
func (s *Search) RandomButton() *widget.Button { return s.random.btn }

// RandomMode — режим кнопки 🎲.
func (s *Search) RandomMode() string { return s.random.picker.mode }

// SetTabSuggest включает или выключает выбор подсказки клавишей Tab и сразу
// обновляет описание клавиш в справке; Enter не зависит от настройки.
func (s *Search) SetTabSuggest(on bool) {
	s.tabSuggest = on
	if s.helpKeys != nil {
		s.helpKeys.SetText(helpKeysText(on))
	}
}

// SetSuggestDelay задаёт задержку подсказок (для тестов).
func (s *Search) SetSuggestDelay(d time.Duration) { s.suggDelay = d }

// Suggestions — показанные подсказки.
func (s *Search) Suggestions() []search.TagCount { return s.suggItems }

// SuggestionVisible сообщает, показан ли список подсказок.
func (s *Search) SuggestionVisible() bool { return s.suggestionsVisible() }

// SuggestionActive — номер активной подсказки (-1 — нет).
func (s *Search) SuggestionActive() int { return s.suggActive }

// ChooseSuggestion выбирает подсказку так, как нажатие мышью (для тестов).
func (s *Search) ChooseSuggestion(i int) { s.chooseSuggestion(i) }

// PressKey посылает клавишу полю так, как драйвер (для тестов).
func (s *Search) PressKey(name fyne.KeyName) {
	s.entry.TypedKey(&fyne.KeyEvent{Name: name})
}

// AcceptsTab — поле перехватывает Tab (для тестов).
func (s *Search) AcceptsTab() bool { return s.entry.AcceptsTab() }

// SetCursor ставит курсор в позицию pos (в рунах) для тестов контекста.
func (s *Search) SetCursor(pos int) {
	s.entry.CursorRow, s.entry.CursorColumn = 0, pos
	s.entry.Refresh()
}

// ChipLabels — подписи чипов свободных исключений.
func (s *Search) ChipLabels() []string {
	out := make([]string, len(s.chipTokens))
	for i, tok := range s.chipTokens {
		out[i] = strings.TrimSpace(strings.ReplaceAll(tok.Body, `"`, ""))
	}
	return out
}

// ChipsVisible сообщает, показаны ли чипы исключений.
func (s *Search) ChipsVisible() bool { return s.chips != nil && s.chips.Visible() }

// EmptyClearVisible сообщает, показана ли кнопка очистки пустой выдачи.
func (s *Search) EmptyClearVisible() bool { return s.emptyClear != nil && s.emptyClear.Visible() }

// HelpKeysText — описание клавиш подсказок в справке.
func (s *Search) HelpKeysText() string {
	if s.helpKeys == nil {
		return ""
	}
	return s.helpKeys.Text
}

// HighlightTerms — термины подсветки последней выдачи (для тестов).
func (s *Search) HighlightTerms() []string { return s.grid.highlights }
