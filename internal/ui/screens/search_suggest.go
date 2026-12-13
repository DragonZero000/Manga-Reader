package screens

import (
	"context"
	"image/color"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"mangareader/internal/i18n"
	"mangareader/internal/search"
)

// searchEntry — поле поиска с навигацией по подсказкам: стрелки, Enter,
// Escape и условный Tab. Остальные клавиши — обычное поле ввода.
type searchEntry struct {
	widget.Entry
	// onKey обрабатывает клавишу подсказок; true — клавиша обработана.
	onKey      func(*fyne.KeyEvent) bool
	acceptsTab func() bool
}

var _ fyne.Tabbable = (*searchEntry)(nil)

// keyModifierer — драйвер, знающий модификаторы текущего нажатия. На ПК это
// desktop.Driver, на Android — mobile-драйвер с аппаратной клавиатурой.
type keyModifierer interface {
	CurrentKeyModifiers() fyne.KeyModifier
}

// shiftPressed сообщает, нажат ли Shift вместе с текущей клавишей. Драйвер
// без модификаторов (экранная клавиатура Android) Shift не передаёт.
func shiftPressed() bool {
	m, ok := fyne.CurrentApp().Driver().(keyModifierer)
	return ok && m.CurrentKeyModifiers()&fyne.KeyModifierShift != 0
}

func newSearchEntry() *searchEntry {
	e := &searchEntry{}
	e.ExtendBaseWidget(e)
	return e
}

// AcceptsTab — Tab перехватывается только когда подсказки видимы и настройка
// включена; иначе драйвер выполняет обычный переход фокуса.
func (e *searchEntry) AcceptsTab() bool {
	return e.acceptsTab != nil && e.acceptsTab()
}

func (e *searchEntry) TypedKey(ev *fyne.KeyEvent) {
	if ev.Name == fyne.KeyTab && shiftPressed() {
		// Shift+Tab всегда оставляет обычный обратный переход фокуса
		if c := fyne.CurrentApp().Driver().CanvasForObject(e); c != nil {
			c.FocusPrevious()
		}
		return
	}
	if e.onKey != nil && e.onKey(ev) {
		return
	}
	e.Entry.TypedKey(ev)
}

// suggestionRow — строка подсказки: тип, имя с подсвеченным префиксом и число
// произведений. Нажатие мышью или касание выбирает подсказку.
type suggestionRow struct {
	widget.BaseWidget
	bg      *canvas.Rectangle
	content fyne.CanvasObject
	active  bool
	onTap   func()
}

var _ fyne.Tappable = (*suggestionRow)(nil)

func newSuggestionRow(tc search.TagCount, prefix string, onTap func()) *suggestionRow {
	r := &suggestionRow{onTap: onTap}
	typ := widget.NewLabel(tagTypeLabel(tc.Tag.Type))
	count := widget.NewLabelWithStyle(strconv.Itoa(tc.Count), fyne.TextAlignTrailing, fyne.TextStyle{})
	name := widget.NewRichText(highlightSegments(tc.Tag.Name, []string{prefix})...)
	if len(name.Segments) == 0 {
		name = widget.NewRichText(&widget.TextSegment{Text: tc.Tag.Name,
			Style: widget.RichTextStyle{Inline: true}})
	}
	name.Wrapping = fyne.TextWrapOff
	name.Truncation = fyne.TextTruncateEllipsis
	r.bg = canvas.NewRectangle(color.Transparent)
	r.bg.CornerRadius = theme.InputRadiusSize()
	r.content = container.NewBorder(nil, nil, typ, count, name)
	r.ExtendBaseWidget(r)
	return r
}

func (r *suggestionRow) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(r.bg, r.content))
}

func (r *suggestionRow) Tapped(*fyne.PointEvent) {
	if r.onTap != nil {
		r.onTap()
	}
}

// setActive подсвечивает строку выбранной с клавиатуры.
func (r *suggestionRow) setActive(on bool) {
	if r.active == on {
		return
	}
	r.active = on
	r.bg.FillColor = color.Transparent
	if on {
		r.bg.FillColor = theme.Color(theme.ColorNameHover)
	}
	r.bg.Refresh()
}

// tagTypeLabel — локализованная подпись типа тега.
func tagTypeLabel(typ string) string {
	if typ == "" {
		return i18n.T("tags.tag")
	}
	key := "tags." + typ
	if s := i18n.T(key); s != key {
		return s
	}
	return i18n.T("tags.other")
}

// scheduleSuggest (пере)запускает запрос подсказок после короткой паузы.
// Прежние варианты относятся к другому тексту и сразу скрываются: выбрать
// устаревшую подсказку нельзя даже при совпадении длины токена.
func (s *Search) scheduleSuggest() {
	s.clearSuggestions()
	ctx, ok := search.AnalyzeSuggestion(s.entry.Text, s.cursorOffset())
	if !ok || utf8.RuneCountInString(ctx.Prefix) < minSuggestPrefix {
		return
	}
	gen := s.suggGen
	reqCtx, cancel := context.WithCancel(context.Background())
	s.suggCancel = cancel
	s.suggTimer = time.AfterFunc(s.suggDelay, func() {
		s.do(func() {
			if gen != s.suggGen {
				return // текст уже изменился
			}
			text := s.entry.Text
			go func() {
				tags, err := s.index.SuggestTags(reqCtx, ctx.Type, ctx.Prefix, maxSuggestions)
				s.do(func() {
					if gen != s.suggGen || reqCtx.Err() != nil || s.entry.Text != text {
						return // устаревший ответ
					}
					cur, ok := search.AnalyzeSuggestion(s.entry.Text, s.cursorOffset())
					if err != nil || !ok || cur != ctx {
						s.clearSuggestions()
						return
					}
					s.showSuggestions(ctx, tags)
				})
			}()
		})
	})
}

// cancelSuggest отменяет ожидающий запрос подсказок.
func (s *Search) cancelSuggest() {
	s.suggGen++
	if s.suggTimer != nil {
		s.suggTimer.Stop()
		s.suggTimer = nil
	}
	if s.suggCancel != nil {
		s.suggCancel()
		s.suggCancel = nil
	}
}

// clearSuggestions скрывает список и отменяет запрос подсказок.
func (s *Search) clearSuggestions() {
	s.cancelSuggest()
	s.suggItems, s.suggRows = nil, nil
	s.suggActive = -1
	if s.suggBox == nil {
		return
	}
	if len(s.suggBox.Objects) > 0 {
		s.suggBox.Objects = nil
		s.suggBox.Refresh()
	}
	s.suggBox.Hide()
}

// showSuggestions показывает не более maxSuggestions строк подсказок.
func (s *Search) showSuggestions(ctx search.SuggestContext, tags []search.TagCount) {
	if len(tags) == 0 {
		s.clearSuggestions()
		return
	}
	if len(tags) > maxSuggestions {
		tags = tags[:maxSuggestions]
	}
	rows := make([]fyne.CanvasObject, len(tags))
	s.suggRows = make([]*suggestionRow, len(tags))
	for i, tc := range tags {
		i := i
		r := newSuggestionRow(tc, ctx.Prefix, func() { s.chooseSuggestion(i) })
		s.suggRows[i] = r
		rows[i] = r
	}
	s.suggItems, s.suggCtx, s.suggActive = tags, ctx, -1
	s.suggBox.Objects = rows
	s.suggBox.Refresh()
	s.suggBox.Show()
}

// suggestionsVisible — список подсказок показан.
func (s *Search) suggestionsVisible() bool {
	return s.suggBox != nil && s.suggBox.Visible() && len(s.suggItems) > 0
}

// moveSuggestion переносит активный вариант на delta; без активного — первый
// в направлении движения.
func (s *Search) moveSuggestion(delta int) {
	n := len(s.suggItems)
	if n == 0 {
		return
	}
	i := s.suggActive
	if i < 0 {
		i = 0
		if delta < 0 {
			i = n - 1
		}
	} else {
		i = min(max(i+delta, 0), n-1)
	}
	s.suggActive = i
	for j, r := range s.suggRows {
		r.setActive(j == i)
	}
}

// cursorOffset — позиция курсора в рунах, не выходящая за текст (программное
// SetText может оставить старую позицию до обновления курсора).
func (s *Search) cursorOffset() int {
	pos := s.entry.CursorTextOffset()
	if n := utf8.RuneCountInString(s.entry.Text); pos > n {
		return n
	}
	return max(0, pos)
}

// chooseSuggestion подставляет тег варианта i корректным выражением
// «тип:"имя"» и сохраняет фокус в поле.
func (s *Search) chooseSuggestion(i int) {
	if i < 0 || i >= len(s.suggItems) {
		return
	}
	ctx := s.suggCtx
	cur, ok := search.AnalyzeSuggestion(s.entry.Text, s.cursorOffset())
	if !ok || cur != ctx {
		// текст у курсора другой: подсказка относится к прежнему контексту
		s.clearSuggestions()
		return
	}
	text, pos := ctx.Replace(s.entry.Text, s.suggItems[i].Tag)
	s.clearSuggestions()
	s.replaceText(text, pos)
	if c := fyne.CurrentApp().Driver().CanvasForObject(s.entry); c != nil {
		c.Focus(s.entry)
	}
}

// replaceText меняет текст поля как пользователь, но без запроса подсказок:
// в режиме «При вводе» перезапускается стандартная задержка поиска.
func (s *Search) replaceText(text string, pos int) {
	s.filling = true
	s.entry.SetText(text)
	s.filling = false
	s.entry.CursorRow, s.entry.CursorColumn = 0, min(pos, utf8.RuneCountInString(text))
	s.entry.Refresh()
	s.updateChips()
	s.changed()
}

// suggestionKey — стрелки, Enter, Escape и Tab для подсказок; true — клавиша
// обработана и обычное поведение поля не выполняется.
func (s *Search) suggestionKey(ev *fyne.KeyEvent) bool {
	visible := s.suggestionsVisible()
	switch ev.Name {
	case fyne.KeyDown:
		if !visible {
			return false
		}
		s.moveSuggestion(1)
		return true
	case fyne.KeyUp:
		if !visible {
			return false
		}
		s.moveSuggestion(-1)
		return true
	case fyne.KeyEscape:
		if !visible {
			return false
		}
		s.clearSuggestions()
		return true
	case fyne.KeyReturn, fyne.KeyEnter:
		if visible && s.suggActive >= 0 {
			s.chooseSuggestion(s.suggActive)
			return true
		}
		return false
	case fyne.KeyTab:
		if !s.tabSuggest || !visible {
			return false
		}
		i := s.suggActive
		if i < 0 {
			i = 0
		}
		s.chooseSuggestion(i)
		return true
	}
	return false
}

// --- чипы исключений ---

// updateChips перестраивает чипы свободных исключений из строки запроса.
func (s *Search) updateChips() {
	if s.chips == nil {
		return
	}
	var objs []fyne.CanvasObject
	s.chipTokens = s.chipTokens[:0]
	for _, tok := range search.Lex(s.entry.Text) {
		if !tok.FreeNegative() || tok.Term() == "" {
			continue
		}
		tok := tok
		label := strings.TrimSpace(strings.ReplaceAll(tok.Body, `"`, ""))
		b := widget.NewButtonWithIcon(label, theme.CancelIcon(), func() { s.removeChip(tok) })
		b.Importance = widget.LowImportance
		objs = append(objs, b)
		s.chipTokens = append(s.chipTokens, tok)
	}
	if len(objs) == 0 {
		if len(s.chips.Objects) > 0 {
			s.chips.Objects = nil
			s.chips.Refresh()
		}
		s.chips.Hide()
		return
	}
	s.chips.Objects = objs
	s.chips.Refresh()
	s.chips.Show()
}

// removeChip удаляет исходный токен исключения обычным путём изменения запроса.
func (s *Search) removeChip(tok search.Token) {
	text := s.entry.Text
	if tok.End > utf8.RuneCountInString(text) {
		s.updateChips() // текст уже изменился — чип устарел
		return
	}
	pos := s.entry.CursorTextOffset()
	if pos > tok.End {
		pos -= tok.End - tok.Start
	} else if pos > tok.Start {
		pos = tok.Start
	}
	s.clearSuggestions()
	s.replaceText(search.CutToken(text, tok), pos)
}

// highlightTerms — положительные свободные термины и условия title: последнего
// запроса; ими подсвечиваются названия карточек.
func highlightTerms(q search.Query) []string {
	terms := append([]string(nil), q.Terms...)
	for _, f := range q.Filters {
		if f.Field == search.FieldTitle && f.Op == search.OpContains {
			terms = append(terms, f.Value.Text)
		}
	}
	return terms
}

// highlightSegments делит title на части с подсветкой совпадений terms; nil —
// совпадений нет. Нормализация может менять длину строки (NFKC: «ﬃ» → «ffi»,
// составная «é» из «e» и знака ударения), поэтому границы нормализованной
// строки сопоставляются с исходными рунами, а не отключают подсветку.
func highlightSegments(title string, terms []string) []widget.RichTextSegment {
	nt := search.Normalize(title)
	nr, orig := []rune(nt), []rune(title)
	if nt == "" {
		return nil
	}
	normOff := normOffsets(orig, len(nr))
	var ranges [][2]int
	for _, term := range terms {
		t := search.Normalize(term)
		if t == "" {
			continue
		}
		for off := 0; off <= len(nt); {
			i := strings.Index(nt[off:], t)
			if i < 0 {
				break
			}
			from := utf8.RuneCountInString(nt[:off+i])
			to := from + utf8.RuneCountInString(t)
			ranges = append(ranges, origRange(normOff, from, to))
			off += i + len(t)
		}
	}
	if len(ranges) == 0 {
		return nil
	}
	sort.Slice(ranges, func(i, j int) bool { return ranges[i][0] < ranges[j][0] })
	merged := [][2]int{ranges[0]}
	for _, r := range ranges[1:] {
		last := &merged[len(merged)-1]
		if r[0] <= last[1] {
			last[1] = max(last[1], r[1])
			continue
		}
		merged = append(merged, r)
	}
	normal := widget.RichTextStyle{Inline: true}
	marked := widget.RichTextStyle{Inline: true, ColorName: theme.ColorNamePrimary,
		TextStyle: fyne.TextStyle{Bold: true}}
	var segs []widget.RichTextSegment
	prev := 0
	for _, r := range merged {
		if r[0] > prev {
			segs = append(segs, &widget.TextSegment{Text: string(orig[prev:r[0]]), Style: normal})
		}
		segs = append(segs, &widget.TextSegment{Text: string(orig[r[0]:r[1]]), Style: marked})
		prev = r[1]
	}
	if prev < len(orig) {
		segs = append(segs, &widget.TextSegment{Text: string(orig[prev:]), Style: normal})
	}
	return segs
}

// normOffsets возвращает границы исходных рун в нормализованной строке:
// normOff[i] — начало i-й исходной руны, normOff[len(orig)] — конец. При
// совпадении длин отображение тривиально. Нормализация префикса может дать
// больше рун, чем вся строка (незавершённая составная последовательность) —
// значения ограничиваются длиной normLen.
func normOffsets(orig []rune, normLen int) []int {
	off := make([]int, len(orig)+1)
	if len(orig) == normLen {
		for i := range off {
			off[i] = i
		}
		return off
	}
	for i := range off {
		off[i] = min(utf8.RuneCountInString(search.Normalize(string(orig[:i]))), normLen)
	}
	// монотонность: граница не может отступать назад
	for i := 1; i < len(off); i++ {
		off[i] = max(off[i], off[i-1])
	}
	return off
}

// origRange переводит диапазон нормализованной строки [from, to) в диапазон
// исходных рун: руна, в которую попадает начало, и первая руна за концом.
func origRange(normOff []int, from, to int) [2]int {
	n := len(normOff) - 1
	start := 0
	for start < n && normOff[start+1] <= from {
		start++
	}
	end := start
	for end < n && normOff[end] < to {
		end++
	}
	if end < start {
		end = start
	}
	return [2]int{start, end}
}
