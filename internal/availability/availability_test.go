package availability

import (
	"fmt"
	"sync"
	"testing"

	"mangareader/internal/model"
)

func TestNormalizeURL(t *testing.T) {
	cases := []struct{ raw, want string }{
		{"https://site.example/g/535147/", "site.example/g/535147"},
		{"http://Site.Example/g/1/", "site.example/g/1"},
		{"HTTPS://SITE.EXAMPLE/g/1", "site.example/g/1"},
		{"https://site.example/", "site.example/"},
		{"https://site.example", "site.example/"},
		{"https://site.example/g/1/?utm_source=ads&utm_medium=x#top", "site.example/g/1"},
		{"https://site.example/g?id=2&b=1&a=1", "site.example/g?a=1&b=1&id=2"},
		{"https://site.example:443/g/1/", "site.example/g/1"},
		{"http://site.example:80/g/1/", "site.example/g/1"},
		{"https://site.example:8443/g/1/", "site.example:8443/g/1"},
		{"https://site.example/g?id=1", "site.example/g?id=1"},
		{"https://site.example/g?id=2", "site.example/g?id=2"},
		{"https://sub.site.example/g/1/", "sub.site.example/g/1"},
		{"ftp://site.example/g/1", ""},
		{"javascript:alert(1)", ""},
		{"not a url", ""},
		{"", ""},
		{"https://site.example/g/1/?utm_source=one&UTM_Campaign=two", "site.example/g/1"},
	}
	for _, c := range cases {
		if got := NormalizeURL(c.raw); got != c.want {
			t.Errorf("NormalizeURL(%q) = %q, ожидалось %q", c.raw, got, c.want)
		}
	}
	// http и https эквивалентны
	if NormalizeURL("http://site.example/g/1/") != NormalizeURL("https://site.example/g/1") {
		t.Error("http и https должны быть эквивалентны")
	}
	// завершающий слеш и его отсутствие в корне
	if NormalizeURL("https://site.example/") != NormalizeURL("https://site.example") {
		t.Error("корень с / и без / должен совпадать")
	}
}

func TestNormalizeTitle(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Ашенная Корона!", "ашенная корона"},
		{"  Ашенная   корона  ", "ашенная корона"},
		{"Re:Zero — Том 1", "re zero том 1"},
		{"Корона", "корона"},
		{"ab", ""}, // короче 3 рун
		{"ab!", ""},
		{"", ""},
		{"!!!", ""},
	}
	for _, c := range cases {
		if got := NormalizeTitle(c.in); got != c.want {
			t.Errorf("NormalizeTitle(%q) = %q, ожидалось %q", c.in, got, c.want)
		}
	}
	if NormalizeTitle("Корона") == NormalizeTitle("Корона — Том 1") {
		t.Error("подстрока не должна считаться совпадением")
	}
}

func TestParseBlacklist(t *testing.T) {
	got := ParseBlacklist("Site.Example\n*.example.org\nhttps://Foo.Bar/path?x=1\nnot a domain\nhttp://\n@@@\nsub.site.example.")
	want := []string{"example.org", "foo.bar", "site.example", "sub.site.example"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("ParseBlacklist = %v, ожидалось %v", got, want)
	}
	st := Settings{Blacklist: "site.example example.org"}.Normalized()
	for host, blocked := range map[string]bool{
		"site.example":       true,
		"SITE.EXAMPLE":       true,
		"manga.site.example": true,
		"example.org":        true,
		"a.b.example.org":    true,
		"other.example":      false,
		"notexample.org":     false,
		"":                   false,
	} {
		if st.BlockedHost(host) != blocked {
			t.Errorf("BlockedHost(%q) = %v, ожидалось %v", host, !blocked, blocked)
		}
	}
	if !st.BlockedURL("https://manga.site.example/g/1/") {
		t.Error("BlockedURL поддомена")
	}
	if st.BlockedURL("https://other.example/g/1/") {
		t.Error("другой сайт затронут")
	}
}

func gallery(rel, title, alt, rawURL string) model.Gallery {
	return model.Gallery{Key: model.LocalKey(rel), Title: title, AltTitle: alt, SourceURL: rawURL}
}

func TestServiceLookupAndPriority(t *testing.T) {
	svc := NewService()
	if svc.Version() != 0 {
		t.Fatalf("начальная версия %d", svc.Version())
	}
	gs := []model.Gallery{
		gallery("b.zip", "Корона", "", "https://site.example/g/2/"),
		gallery("a.zip", "Ашенная Корона", "Ash Crown", "http://Site.Example/g/1/"),
		gallery("c.zip", "Аб", "", ""),
	}
	if !svc.Update(gs) {
		t.Fatal("первое обновление должно изменить версию")
	}
	if svc.Version() != 1 {
		t.Fatalf("версия после первого обновления %d", svc.Version())
	}
	// повтор того же содержимого (в другом порядке) версию не меняет
	rev := []model.Gallery{gs[2], gs[1], gs[0]}
	if svc.Update(rev) || svc.Version() != 1 {
		t.Fatalf("одинаковый снимок изменил версию: %d", svc.Version())
	}

	if key, ok := svc.LookupURL("https://site.example/g/1"); !ok || key != "local:a.zip" {
		t.Fatalf("LookupURL = %q %v", key, ok)
	}
	if key, ok := svc.LookupURL("https://site.example/g/1/?utm_source=x#y"); !ok || key != "local:a.zip" {
		t.Fatalf("LookupURL с utm = %q %v", key, ok)
	}
	if _, ok := svc.LookupURL("https://site.example/g/999/"); ok {
		t.Fatal("несуществующий URL найден")
	}
	if key, ok := svc.LookupTitle("Ашенная корона!"); !ok || key != "local:a.zip" {
		t.Fatalf("LookupTitle = %q %v", key, ok)
	}
	// подстрока не совпадает
	if _, ok := svc.LookupTitle("Корона — Том 1"); ok {
		t.Fatal("подстрока не должна находить произведение")
	}
	// короткие названия не участвуют
	if _, ok := svc.LookupTitle("Аб"); ok {
		t.Fatal("название из двух рун не должно участвовать")
	}
	// приоритет URL над названием: ссылка a.zip, текст «Корона» (b.zip)
	if key, ok := svc.Lookup("https://site.example/g/1/", "Корона"); !ok || key != "local:a.zip" {
		t.Fatalf("приоритет URL нарушен: %q %v", key, ok)
	}
	if key, ok := svc.Lookup("", "Корона"); !ok || key != "local:b.zip" {
		t.Fatalf("запасное название: %q %v", key, ok)
	}
	if e, ok := svc.OpenTarget("local:a.zip"); !ok || e.Title != "Ашенная Корона" || e.URL != "site.example/g/1" {
		t.Fatalf("OpenTarget = %+v %v", e, ok)
	}
	if _, ok := svc.OpenTarget("local:none.zip"); ok {
		t.Fatal("неизвестный ключ открыт")
	}

	// дубли: стабильно выбирается первый по ключу
	dup := []model.Gallery{
		gallery("z.zip", "Дубликат", "", "https://site.example/same/"),
		gallery("m.zip", "Дубликат", "", "https://site.example/same/"),
	}
	svc.Update(dup)
	if key, ok := svc.LookupURL("https://site.example/same"); !ok || key != "local:m.zip" {
		t.Fatalf("дубль URL: %q %v", key, ok)
	}
	if key, ok := svc.LookupTitle("дубликат"); !ok || key != "local:m.zip" {
		t.Fatalf("дубль названия: %q %v", key, ok)
	}

	// Works и версия
	w := svc.Works()
	if w.Version != svc.Version() || len(w.URLs) != 1 || len(w.Titles) != 1 || len(w.Keys) != 2 {
		t.Fatalf("Works = %+v", w)
	}
	// изменение SourceURL меняет версию
	changed := []model.Gallery{
		gallery("z.zip", "Дубликат", "", "https://site.example/other/"),
		gallery("m.zip", "Дубликат", "", "https://site.example/same/"),
	}
	before := svc.Version()
	if !svc.Update(changed) || svc.Version() != before+1 {
		t.Fatalf("изменение URL: версия %d", svc.Version())
	}
	// удаление работы меняет версию
	if !svc.Update(changed[:1]) || svc.Version() != before+2 {
		t.Fatalf("удаление: версия %d", svc.Version())
	}
	if _, ok := svc.OpenTarget("local:m.zip"); ok {
		t.Fatal("удалённая работа осталась в индексе")
	}
}

func TestServiceSettings(t *testing.T) {
	svc := NewService()
	def := svc.Settings()
	if !def.Show || !def.CurrentPage || def.TitleMatch || def.Style != StyleIconText || def.Click != ClickCard || len(def.Domains) != 0 {
		t.Fatalf("настройки по умолчанию: %+v", def)
	}
	svc.SetSettings(Settings{Show: true, Style: StyleIcon, Click: ClickApp, CurrentPage: false, Blacklist: "site.example"})
	st := svc.Settings()
	if st.Style != StyleIcon || st.Click != ClickApp || st.CurrentPage || len(st.Domains) != 1 || st.Domains[0] != "site.example" {
		t.Fatalf("сохранённые настройки: %+v", st)
	}
	// провайдер настроек имеет приоритет и читается на каждый запрос
	cur := Settings{Show: false, Blacklist: "example.org"}
	svc.SetSettingsProvider(func() Settings { return cur })
	if st := svc.Settings(); st.Show || len(st.Domains) != 1 || st.Domains[0] != "example.org" {
		t.Fatalf("настройки провайдера: %+v", st)
	}
	cur = Settings{Show: true, TitleMatch: true, Label: "В библиотеке"}
	state := svc.State()
	if !state.Settings.Show || !state.Settings.TitleMatch || state.Settings.Label != "В библиотеке" {
		t.Fatalf("снимок состояния устарел: %+v", state)
	}
}

func TestServiceConcurrent(t *testing.T) {
	svc := NewService()
	gs := []model.Gallery{
		gallery("a.zip", "Ашенная Корона", "", "https://site.example/g/1/"),
		gallery("b.zip", "Корона", "", "https://site.example/g/2/"),
	}
	svc.Update(gs)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				switch n % 4 {
				case 0:
					svc.Update(gs[:1+n%2])
				case 1:
					svc.LookupURL("https://site.example/g/1/")
					svc.LookupTitle("ашенная корона")
				case 2:
					_ = svc.Works()
					_ = svc.State()
				case 3:
					svc.OpenTarget("local:a.zip")
				}
			}
		}(i)
	}
	wg.Wait()
	if svc.Version() == 0 {
		t.Fatal("версия не выросла")
	}
	if _, ok := svc.LookupURL("https://site.example/g/1/"); !ok {
		t.Fatal("после конкурентных обновлений индекс потерял работу")
	}
}
