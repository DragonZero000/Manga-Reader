package screens

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"mangareader/internal/app"
	"mangareader/internal/library"
	"mangareader/internal/model"
	"mangareader/internal/search"
	"mangareader/internal/storage"
)

// suggestIndex — MemIndex с подменяемым SuggestTags.
type suggestIndex struct {
	*search.MemIndex
	mu      sync.Mutex
	suggest func(context.Context, string, string, int) ([]search.TagCount, error)
}

func (s *suggestIndex) SuggestTags(ctx context.Context, typ, prefix string, limit int) ([]search.TagCount, error) {
	s.mu.Lock()
	fn := s.suggest
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx, typ, prefix, limit)
	}
	return s.MemIndex.SuggestTags(ctx, typ, prefix, limit)
}

func (s *suggestIndex) setSuggest(fn func(context.Context, string, string, int) ([]search.TagCount, error)) {
	s.mu.Lock()
	s.suggest = fn
	s.mu.Unlock()
}

// newSuggestSearch — экран поиска с индексом gs и очередью UI-функций.
func newSuggestSearch(t *testing.T, gs ...model.Gallery) (*Search, *suggestIndex, func()) {
	t.Helper()
	idx := &suggestIndex{MemIndex: search.NewMemIndex()}
	for _, g := range gs {
		if err := idx.Upsert(context.Background(), g); err != nil {
			t.Fatal(err)
		}
	}
	svc := app.NewForTest(library.NewDirSource(t.TempDir(), idx), idx, storage.NewMemSettings())
	sc := NewSearch(svc, NewGridMetrics(svc.Settings), &GalleryActions{Open: func(model.Gallery) {}})
	q := make(chan func(), 1024)
	sc.SetDispatcher(func(f func()) { q <- f })
	sc.grid.do = func(func()) {} // обложки не нужны: без фонового применения
	sc.SetDelay(50 * time.Millisecond)
	sc.SetSuggestDelay(time.Millisecond)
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
	return sc, idx, pump
}

func tagGallery(id string, tags ...model.Tag) model.Gallery {
	g := model.Gallery{Key: model.LocalKey(id), Title: id,
		Pages: []model.Page{{Name: "1.jpg"}}, File: model.FileInfo{Size: 10, ModTime: time.Now()}}
	g.Tags = append(g.Tags, tags...)
	return g
}

func waitSuggest(t *testing.T, pump func(), sc *Search, what string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		pump()
		if sc.SuggestionVisible() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("не дождались подсказок: %s", what)
}

func TestSuggestionsChooseByKeyboard(t *testing.T) {
	sc, _, pump := newSuggestSearch(t, tagGallery("a.zip",
		model.NewTag("tag", "alpha"), model.NewTag("tag", "album"),
		model.NewTag("tag", "alias"), model.NewTag("tag", "other")))
	sc.TypeText("al")
	waitSuggest(t, pump, sc, "al")
	if got := len(sc.Suggestions()); got != 3 {
		t.Fatalf("подсказок %d", got)
	}
	if sc.SuggestionActive() != -1 {
		t.Fatal("до стрелок активного варианта быть не должно")
	}
	sc.PressKey(fyne.KeyDown)
	if sc.SuggestionActive() != 0 {
		t.Fatalf("активный вариант %d", sc.SuggestionActive())
	}
	sc.PressKey(fyne.KeyEnter)
	if sc.Query() != `tag:"album"` {
		t.Fatalf("запрос %q", sc.Query())
	}
	if sc.SuggestionVisible() {
		t.Fatal("после выбора список должен скрыться")
	}
}

func TestSuggestionsTypedNegativeAndTab(t *testing.T) {
	sc, _, pump := newSuggestSearch(t, tagGallery("a.zip",
		model.NewTag("artist", "alice"), model.NewTag("artist", "alan"),
		model.NewTag("tag", "school"), model.NewTag("tag", "school days")))
	// явный тип ограничивает варианты
	sc.TypeText("artist:al")
	waitSuggest(t, pump, sc, "artist:al")
	if tags := sc.Suggestions(); len(tags) != 2 {
		t.Fatalf("artist:al → %v", tags)
	}
	// Tab без активного варианта выбирает первый и сохраняет фокус в поле
	if !sc.AcceptsTab() {
		t.Fatal("Tab должен перехватываться при видимом списке")
	}
	sc.PressKey(fyne.KeyTab)
	if got := sc.Query(); got != `artist:"alan"` {
		t.Fatalf("после Tab %q", got)
	}
	if sc.SuggestionVisible() {
		t.Fatal("после Tab список должен скрыться")
	}

	// отрицательный свободный ввод сохраняет ведущий «-»
	sc.TypeText("-sch")
	waitSuggest(t, pump, sc, "-sch")
	sc.PressKey(fyne.KeyDown)
	sc.PressKey(fyne.KeyEnter)
	if got := sc.Query(); got != `-tag:"school"` {
		t.Fatalf("отрицание: %q", got)
	}
}

func TestSuggestionsSpecialContexts(t *testing.T) {
	sc, _, pump := newSuggestSearch(t, tagGallery("a.zip", model.NewTag("tag", "alpha")))
	for _, text := range []string{"a", "custom-tag:al", "hidden-tag:al", "pages:2", "title:al"} {
		sc.TypeText(text)
		time.Sleep(10 * time.Millisecond)
		pump()
		if sc.SuggestionVisible() {
			t.Fatalf("%q: подсказки не должны появляться", text)
		}
	}

	// Escape только скрывает список
	sc.TypeText("al")
	waitSuggest(t, pump, sc, "al")
	sc.PressKey(fyne.KeyEscape)
	if sc.SuggestionVisible() || sc.Query() != "al" {
		t.Fatalf("Escape: видимы %v, запрос %q", sc.SuggestionVisible(), sc.Query())
	}
	if sc.AcceptsTab() {
		t.Fatal("без списка Tab не перехватывается")
	}
}

func TestSuggestionsStaleResponse(t *testing.T) {
	sc, idx, pump := newSuggestSearch(t, tagGallery("a.zip",
		model.NewTag("tag", "alpha"), model.NewTag("tag", "album"),
		model.NewTag("artist", "alice")))
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	idx.setSuggest(func(ctx context.Context, typ, prefix string, limit int) ([]search.TagCount, error) {
		if typ == "" && prefix == "al" {
			entered <- struct{}{}
			<-release
		}
		return idx.MemIndex.SuggestTags(ctx, typ, prefix, limit)
	})
	sc.TypeText("al")
	deadline := time.Now().Add(3 * time.Second)
	waiting := true
	for waiting && time.Now().Before(deadline) {
		pump()
		select {
		case <-entered:
			waiting = false
		default:
			time.Sleep(5 * time.Millisecond)
		}
	}
	if waiting {
		t.Fatal("запрос подсказок не начался")
	}
	sc.TypeText("artist:al")
	close(release)
	waitSuggest(t, pump, sc, "artist:al")
	if tags := sc.Suggestions(); len(tags) != 1 || tags[0].Tag.Type != "artist" {
		t.Fatalf("устаревший ответ показан: %v", tags)
	}
}

// Смена текста на другой префикс той же длины сразу скрывает прежние
// подсказки: Enter/Tab не подставят тег для старого префикса даже до ответа.
func TestSuggestionsStaleSameLength(t *testing.T) {
	sc, _, pump := newSuggestSearch(t, tagGallery("a.zip",
		model.NewTag("tag", "alpha"), model.NewTag("tag", "argon")))
	sc.TypeText("al")
	waitSuggest(t, pump, sc, "al")
	if len(sc.Suggestions()) == 0 {
		t.Fatal("нет подсказок для al")
	}
	sc.SetSuggestDelay(time.Second) // новый ответ придёт позже
	sc.TypeText("ar")               // та же длина токена
	if sc.SuggestionVisible() || len(sc.Suggestions()) != 0 {
		t.Fatal("прежние подсказки остались видны")
	}
	// выбор напрямую по номеру тоже ничего не подставляет
	sc.chooseSuggestion(0)
	if got := sc.Query(); got != "ar" {
		t.Fatalf("подставлен устаревший тег: %q", got)
	}
	// Tab теперь не перехватывается: драйвер выполнит обычный переход фокуса
	if sc.AcceptsTab() {
		t.Fatal("Tab перехватывается при скрытом списке")
	}
	sc.PressKey(fyne.KeyEnter)
	if got := sc.Query(); got != "ar" {
		t.Fatalf("Enter подставил устаревшую подсказку: %q", got)
	}
}

// Запуск основного поиска отменяет ожидающий запрос подсказок: они не
// появляются после выдачи.
func TestSuggestionsCancelledBySearch(t *testing.T) {
	sc, _, pump := newSuggestSearch(t, tagGallery("a.zip", model.NewTag("tag", "alpha")))
	sc.SetMode(app.SearchModeSubmit)
	sc.SetSuggestDelay(200 * time.Millisecond)
	sc.TypeText("al")
	sc.PressSearch() // поиск запускается раньше задержки подсказок
	time.Sleep(400 * time.Millisecond)
	pump()
	if sc.SuggestionVisible() {
		t.Fatal("подсказки появились после запуска поиска")
	}
}

func TestSuggestionsErrorsAndClear(t *testing.T) {
	sc, idx, pump := newSuggestSearch(t, tagGallery("a.zip", model.NewTag("tag", "alpha")))
	idx.setSuggest(func(context.Context, string, string, int) ([]search.TagCount, error) {
		return nil, context.DeadlineExceeded
	})
	sc.TypeText("al")
	time.Sleep(20 * time.Millisecond)
	pump()
	time.Sleep(20 * time.Millisecond)
	pump()
	if sc.SuggestionVisible() {
		t.Fatal("ошибка подсказок должна скрывать список")
	}
	if sc.StatusText() != "" {
		t.Fatalf("ошибка подсказок попала в статус: %q", sc.StatusText())
	}

	idx.setSuggest(nil)
	sc.TypeText("-al")
	waitSuggest(t, pump, sc, "-al")
	sc.Clear()
	if sc.Query() != "" || sc.SuggestionVisible() || sc.ChipsVisible() {
		t.Fatalf("очистка: %q, подсказки %v, чипы %v", sc.Query(), sc.SuggestionVisible(), sc.ChipsVisible())
	}
}

func TestExcludeChips(t *testing.T) {
	sc, _, _ := newSuggestSearch(t)
	sc.TypeText(`english -school -"magic girl" -tag:x`)
	if got := sc.ChipLabels(); len(got) != 2 || got[0] != "school" || got[1] != "magic girl" {
		t.Fatalf("чипы %q", got)
	}
	if !sc.ChipsVisible() {
		t.Fatal("чипы должны быть видны")
	}
	sc.removeChip(sc.chipTokens[0])
	if got := sc.Query(); got != `english -"magic girl" -tag:x` {
		t.Fatalf("после удаления чипа %q", got)
	}
	if got := sc.ChipLabels(); len(got) != 1 || got[0] != "magic girl" {
		t.Fatalf("чипы после удаления %q", got)
	}
}

func TestSuggestionSubmitModeDoesNotSearch(t *testing.T) {
	sc, _, pump := newSuggestSearch(t, tagGallery("a.zip", model.NewTag("tag", "alpha")))
	sc.SetMode(app.SearchModeSubmit)
	sc.TypeText("al")
	waitSuggest(t, pump, sc, "al")
	sc.ChooseSuggestion(0) // нажатие мышью
	if got := sc.Query(); got != `tag:"alpha"` {
		t.Fatalf("запрос %q", got)
	}
	if sc.Seq() != 0 {
		t.Fatalf("в режиме «По кнопке» выполнен поиск: %d", sc.Seq())
	}
}

func TestHighlightSegments(t *testing.T) {
	segs := highlightSegments("English Name", []string{"english", "name"})
	var text string
	marked := 0
	for _, seg := range segs {
		text += seg.Textual()
		if ts, ok := seg.(*widget.TextSegment); ok && ts.Style.TextStyle.Bold {
			marked++
		}
	}
	if text != "English Name" || marked != 2 {
		t.Fatalf("сегменты %q, подсвечено %d", text, marked)
	}
	if got := highlightSegments("English Name", []string{"school"}); got != nil {
		t.Fatalf("без совпадений: %v", got)
	}
	if got := highlightSegments("Ёлка", []string{"елка"}); len(got) == 0 {
		t.Fatal("совпадение с «ё» не подсвечено")
	}
}

// NFKC меняет длину строки: «ﬃ» раскладывается в «ffi», составная «é»
// стягивается из «e» и знака ударения. Совпадение должно подсвечиваться.
func TestHighlightNormalizationExpansion(t *testing.T) {
	segs := highlightSegments("Oﬃce Story", []string{"office"})
	var text string
	marked := 0
	for _, seg := range segs {
		text += seg.Textual()
		if ts, ok := seg.(*widget.TextSegment); ok && ts.Style.TextStyle.Bold {
			marked++
		}
	}
	if text != "Oﬃce Story" || marked == 0 {
		t.Fatalf("раскладка: %q, подсвечено %d", text, marked)
	}
	if first := segs[0].(*widget.TextSegment); first.Text != "Oﬃce" {
		t.Fatalf("подсвечен не весь фрагмент: %q", first.Text)
	}

	// разложенное ударение: «Cafe» + U+0301
	dec := "Cafe\u0301 au lait"
	segs = highlightSegments(dec, []string{"café"})
	text, marked = "", 0
	for _, seg := range segs {
		text += seg.Textual()
		if ts, ok := seg.(*widget.TextSegment); ok && ts.Style.TextStyle.Bold {
			marked++
		}
	}
	if text != dec || marked == 0 {
		t.Fatalf("составная é: %q, подсвечено %d", text, marked)
	}
}

func TestEmptyResultClearButtonAndHelp(t *testing.T) {
	sc, _, _ := newSuggestSearch(t)
	if !strings.Contains(sc.HelpKeysText(), "Tab") {
		t.Fatalf("справка без Tab: %q", sc.HelpKeysText())
	}
	sc.SetTabSuggest(false)
	if strings.Contains(sc.HelpKeysText(), "Tab") || !strings.Contains(sc.HelpKeysText(), "Enter") {
		t.Fatalf("справка с выключенным Tab: %q", sc.HelpKeysText())
	}

	sc.apply(nil, 0, nil, nil)
	if !sc.EmptyClearVisible() || sc.StatusText() != "Ничего не найдено" {
		t.Fatalf("пустая выдача: кнопка %v, статус %q", sc.EmptyClearVisible(), sc.StatusText())
	}
	sc.apply([]model.Gallery{tagGallery("a.zip")}, 1, nil, nil)
	if sc.EmptyClearVisible() || sc.StatusText() != "Найдено: 1" {
		t.Fatalf("непустая выдача: кнопка %v, статус %q", sc.EmptyClearVisible(), sc.StatusText())
	}
}

func TestTabSuggestSetting(t *testing.T) {
	st := storage.NewMemSettings()
	svc := app.NewForTest(library.NewDirSource(t.TempDir(), search.NewMemIndex()), search.NewMemIndex(), st)
	a := test.NewTempApp(t)
	mk := func() *Settings {
		s := NewSettings(a, a.NewWindow("t"), svc, func(string) {}, nil, nil, nil, nil, nil)
		return s
	}
	s := mk()
	if !s.TabSuggestCheck().Checked {
		t.Fatal("по умолчанию Tab должен быть включён")
	}
	var applied []bool
	s.OnTabSuggest = func(on bool) { applied = append(applied, on) }
	s.TabSuggestCheck().SetChecked(false)
	if v := st.String(app.KeySearchTabSuggest, ""); v != "0" {
		t.Fatalf("сохранено %q", v)
	}
	if len(applied) != 1 || applied[0] {
		t.Fatalf("callback %v", applied)
	}
	if mk().TabSuggestCheck().Checked {
		t.Fatal("после перезапуска Tab снова включён")
	}
}
